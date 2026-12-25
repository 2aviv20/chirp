import { checkBaseUrl, LIVE_URL } from './config.js';
import { ChirpError } from './errors.js';
import { liveIntegration, localIntegration } from './integration.js';
import { proxyAgent, send as sendRequest } from './transport.js';

export { loadConfig } from './config.js';
export { ChirpError } from './errors.js';

const REFRESH_MARGIN_MS = 20_000; // as in app.js
const DEFAULT_PAUSE_S = 60;
const MAX_PAUSE_S = 3600;
const HEADER_SAFE = /^[\x21-\x7e]+$/;

/** Same split as app.js: raw() sends, ensure() keeps the session, call() joins them, search() pages. */
export class ChirpClient {
  // Private fields, so that logging a client shows no key or token.
  #baseUrl;
  #key;
  #integration;
  #timeoutMs;
  #now;
  #send;
  #agents; // one per proxy; empty for direct connections
  #turn = 0;
  #session = { token: null, agent: undefined, expiresAt: 0, validUntil: 0 };
  #busy = null;
  #pausedUntil = 0;
  #params = null;
  #cursor = null;

  constructor({ baseUrl, testerKey, proxies = [] }, { integration, timeoutMs = 10_000, now = Date.now, send = sendRequest } = {}) {
    this.#baseUrl = checkBaseUrl(baseUrl);
    this.#key = testerKey;
    this.#integration = integration ?? (this.#baseUrl === LIVE_URL ? liveIntegration : localIntegration);
    this.#timeoutMs = timeoutMs;
    this.#now = now;
    this.#send = send;
    this.#agents = proxies.map((proxy) => proxyAgent(proxy.reveal(), timeoutMs));
  }

  /** Sends one request and returns { status, contentType, bytes }. Never retries. */
  async raw(method, path, { body, signed = false } = {}) {
    if (this.#now() < this.#pausedUntil) throw rateLimited();

    const token = this.#session.token;
    const headers = {
      'user-agent': 'chirp-nodejs/1.0',
      accept: 'application/json',
      'x-tester': this.#key.reveal(),
    };
    if (token) headers['x-session'] = token;
    if (signed) Object.assign(headers, this.#integration.sign({ method, path, token }));
    if (body) headers['content-type'] = 'application/json';

    const agent = this.#session.agent;
    let response;
    try {
      response = await this.#send(this.#baseUrl + path, {
        method,
        headers,
        body: body && JSON.stringify(body),
        agent,
        timeoutMs: this.#timeoutMs,
      });
    } catch (error) {
      if (agent) this.#leaveProxy(token);
      throw error;
    }
    this.#recordLimits(response);
    return { status: response.status, contentType: response.headers['content-type'] ?? '', bytes: response.bytes };
  }

  /** After a connection failure, the next call opens a session through the next proxy. */
  #leaveProxy(token) {
    if (!token) this.#turn++;
    else if (this.#session.token === token) this.#session.token = null;
  }

  /** Makes sure there is a usable session. Concurrent callers share one attempt. */
  async ensure() {
    if (!this.#busy) {
      if (this.#session.token && this.#now() < this.#session.validUntil - REFRESH_MARGIN_MS) return;
      this.#busy = this.#prepareSession().finally(() => { this.#busy = null; });
    }
    return this.#busy;
  }

  async #prepareSession() {
    const session = this.#session;
    if (!session.token || this.#now() >= session.expiresAt - REFRESH_MARGIN_MS) {
      session.token = null;
      // A session keeps its proxy. The next session gets the next one, but a
      // refusal (403) or a rate limit (429) does not lead to a change of proxy.
      session.agent = this.#agents[this.#turn % this.#agents.length];
      const { token, ttlMs } = this.#parse(await this.raw('POST', '/api/v1/session'));
      if (typeof token !== 'string' || !HEADER_SAFE.test(token) || !(ttlMs > 0)) throw invalidResponse();
      session.token = token;
      this.#turn++;
      session.expiresAt = this.#now() + ttlMs;
    }
    const { ttlMs } = await this.#integration.validate({ token: session.token });
    session.validUntil = Math.min(session.expiresAt, this.#now() + ttlMs);
  }

  /** Sends a signed request in a session and returns the decoded object. */
  async call(method, path, body) {
    await this.ensure();
    const token = this.#session.token;
    let response = await this.raw(method, path, { body, signed: true });
    if (response.status === 401) {
      // As in app.js, an expired session is replaced once. Another caller may
      // already have replaced it.
      if (this.#session.token === token) this.#session.token = null;
      await this.ensure();
      response = await this.raw(method, path, { body, signed: true });
    }
    if (response.status === 200 && response.contentType.includes('protobuf')) {
      return this.#integration.decode(response.bytes, path.includes('typeahead') ? 'TA' : 'Resp');
    }
    return this.#parse(response);
  }

  /** Finds places, hashtags and people, with their ids. */
  async typeahead(text) {
    const q = String(text ?? '').trim().replace(/^#/, '');
    if (!q) throw new ChirpError('invalid_argument', 'the text is empty');
    const { items } = await this.call('GET', '/api/v1/typeahead?q=' + encodeURIComponent(q));
    if (!Array.isArray(items)) throw invalidResponse();
    return items;
  }

  /**
   * Returns one page of posts: { items, total, hasMore }.
   * params is one of { place_id }, { hashtag_id } or { q }.
   */
  async search(params) {
    const names = Object.keys(params ?? {});
    if (names.length !== 1 || !['place_id', 'hashtag_id', 'q'].includes(names[0]) || !String(params[names[0]] ?? '').trim()) {
      throw new ChirpError('invalid_argument', 'search needs exactly one of place_id, hashtag_id or q');
    }
    this.#params = { ...params };
    this.#cursor = null;
    return this.#page();
  }

  /** Returns the next page of the last search. */
  async searchMore() {
    if (!this.#cursor) throw new ChirpError('invalid_argument', 'there are no more pages');
    return this.#page();
  }

  async #page() {
    const params = this.#params;
    // JSON.stringify leaves out an undefined cursor.
    const page = await this.call('POST', '/api/v1/search/posts', { ...params, cursor: this.#cursor ?? undefined });
    if (!Array.isArray(page.items)) throw invalidResponse();
    // A newer search may have started while this one was waiting.
    if (this.#params === params) this.#cursor = page.next_cursor ?? null;
    return { items: page.items, total: page.total, hasMore: Boolean(page.next_cursor) };
  }

  #parse({ status, bytes }) {
    if (status === 429) throw rateLimited();
    let data;
    // JSON.parse quotes its input in errors, so its error is not passed on.
    try { data = JSON.parse(new TextDecoder().decode(bytes)); } catch { /* reported below */ }
    if (status < 200 || status > 299) {
      const reason = this.#safeReason(data);
      throw new ChirpError('http_error', `the server returned status ${status}${reason ? ` (${reason})` : ''}`, { status, reason });
    }
    if (data === null || typeof data !== 'object') throw invalidResponse();
    return data;
  }

  /** Returns an error code such as "forbidden", and nothing that could be a secret. */
  #safeReason(data) {
    const reason = data?.error?.code ?? data?.error;
    if (typeof reason !== 'string' || !/^[a-z_]{1,40}$/.test(reason)) return undefined;
    return [this.#key.reveal(), this.#session.token].some((secret) => secret && reason.includes(secret)) ? undefined : reason;
  }

  /** Stops sending once the server says that a limit is used up. */
  #recordLimits({ status, headers }) {
    if (status !== 429 && headers['ratelimit-remaining'] !== '0') return;
    const seconds = [headers['ratelimit-reset'], headers['retry-after']].map(Number).find((n) => n > 0);
    this.#pausedUntil = Math.max(this.#pausedUntil, this.#now() + Math.min(seconds ?? DEFAULT_PAUSE_S, MAX_PAUSE_S) * 1000);
  }
}

const rateLimited = () => new ChirpError('rate_limited', 'the rate limit was reached');
const invalidResponse = () => new ChirpError('invalid_response', 'the server sent an unexpected response');
