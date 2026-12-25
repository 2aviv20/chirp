import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { inspect } from 'node:util';

import { ChirpClient, loadConfig } from '../src/client.js';

// Every value here is invented. SENTINEL marks what must never be shown.
const KEY = 'dummy-key-SENTINEL';
const TOKEN = 'synthetic-token-SENTINEL';
const SESSION = '/api/v1/session';
const SEARCH = '/api/v1/search/posts';

const session = (token = TOKEN, ttlMs = 1_200_000) => ({ status: 201, json: { token, ttlMs } });

/** Starts a server. Each answer is an object, or a function of the request and its count for that path. */
async function serve(t, answers, options) {
  const requests = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    const path = req.url.split('?')[0];
    const request = { method: req.method, url: req.url, path, headers: req.headers, body };
    requests.push(request);
    let answer = answers[path] ?? { status: 404, json: {} };
    if (typeof answer === 'function') answer = await answer(request, requests.filter((r) => r.path === path).length);
    if (answer === 'hang') return;
    if (answer === 'drop') { req.socket.destroy(); return; }
    res.writeHead(answer.status ?? 200, { 'content-type': 'application/json', ...answer.headers });
    res.end(answer.body ?? JSON.stringify(answer.json));
  });
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  t.after(() => { server.closeAllConnections(); server.close(); });
  const config = loadConfig({ TESTER_KEY: KEY, CHIRP_BASE_URL: `http://127.0.0.1:${server.address().port}` });
  return { client: new ChirpClient(config, options), requests, count: (path) => requests.filter((r) => r.path === path).length };
}

/** Checks an expected failure, and that nothing secret is in the error. */
async function fails(promise, expected) {
  await assert.rejects(promise, (error) => {
    for (const [name, value] of Object.entries(expected)) assert.equal(error[name], value, name);
    assert.doesNotMatch(inspect(error, { showHidden: true, depth: 9 }), /SENTINEL/);
    return true;
  });
}

test('configuration', () => {
  const config = loadConfig({ TESTER_KEY: KEY });
  assert.equal(config.baseUrl, 'http://127.0.0.1:8081');
  assert.equal(config.testerKey.reveal(), KEY);
  const shown = [inspect(config, { showHidden: true }), JSON.stringify(config), `${config.testerKey}`, inspect(new ChirpClient(config), { showHidden: true })];
  for (const text of shown) assert.doesNotMatch(text, /SENTINEL/);

  for (const env of [
    {}, { TESTER_KEY: '' }, { TESTER_KEY: 'SENTINEL key' }, { TESTER_KEY: 'SENTINEL\n' }, { TESTER_KEY: 'SENTINELש' },
    ...['http://chirp.clerix.io', 'https://chirp.clerix.io.example.test', 'https://chirp.clerix.io/?t=SENTINEL', 'http://192.0.2.1', 'http://127.0.0.1.example.test', 'http://user:SENTINEL@127.0.0.1', 'http://127.0.0.1/path', 'nonsense']
      .map((CHIRP_BASE_URL) => ({ TESTER_KEY: KEY, CHIRP_BASE_URL })),
  ]) {
    assert.throws(() => loadConfig(env), (error) => error.code === 'invalid_config' && !error.message.includes('SENTINEL'));
  }
  assert.throws(() => new ChirpClient({ ...config, baseUrl: 'https://example.test' }), { code: 'invalid_config' });
});

test('the key is read from the process environment by default', (t) => {
  const { TESTER_KEY: original } = process.env;
  t.after(() => {
    if (original === undefined) delete process.env.TESTER_KEY;
    else process.env.TESTER_KEY = original;
  });
  process.env.TESTER_KEY = KEY;
  assert.ok(loadConfig().testerKey.reveal() === KEY);
  delete process.env.TESTER_KEY;
  assert.throws(() => loadConfig(), { code: 'invalid_config' });
});

test('live use stops after one session request', async (t) => {
  for (const [status, json, code] of [
    [201, { token: TOKEN, ttlMs: 1_200_000 }, 'unsupported'],
    [403, { error: 'forbidden' }, 'http_error'],
  ]) {
    // Sending is replaced, so nothing reaches the live service.
    const urls = [];
    const send = async (url) => {
      urls.push(url);
      return { status, headers: { 'content-type': 'application/json' }, bytes: Buffer.from(JSON.stringify(json)) };
    };
    const client = new ChirpClient({ ...loadConfig({ TESTER_KEY: KEY }), baseUrl: 'https://chirp.clerix.io' }, { send });
    await fails(client.typeahead('x'), { code });
    assert.deepEqual(urls, ['https://chirp.clerix.io/api/v1/session']);
  }
});

test('requests carry the key, the session and an honest name', async (t) => {
  const { client, requests } = await serve(t, { [SESSION]: session(), [SEARCH]: { json: { items: [] } } });
  await client.search({ q: 'x' });
  const [open, search] = requests;
  assert.deepEqual([open.method, open.url, open.body, open.headers['x-session']], ['POST', SESSION, '', undefined]);
  assert.deepEqual([search.method, search.url, search.body, search.headers['x-session']], ['POST', SEARCH, '{"q":"x"}', TOKEN]);
  assert.equal(search.headers['content-type'], 'application/json');
  for (const { headers, url } of requests) {
    assert.equal(headers['x-tester'], KEY);
    assert.equal(headers['user-agent'], 'chirp-nodejs/1.0');
    assert.equal(headers.accept, 'application/json');
    for (const name of ['origin', 'referer', 'sec-ch-ua', 'x-sig', 'x-ts', 'x-seq', 'x-edge-key']) assert.equal(headers[name], undefined, name);
    assert.doesNotMatch(url, /SENTINEL/);
  }
});

test('concurrent calls share one session, which is renewed before it expires', async (t) => {
  let now = 1_000_000;
  const { client, count } = await serve(t, { [SESSION]: session(TOKEN, 60_000) }, { now: () => now });
  await Promise.all([client.ensure(), client.ensure(), client.ensure()]);
  now += 39_999;
  await client.ensure();
  assert.equal(count(SESSION), 1);
  now += 1; // 20 s before the end
  await client.ensure();
  assert.equal(count(SESSION), 2);
});

test('validation can expire before the session', async (t) => {
  let now = 1_000_000;
  let validations = 0;
  const integration = { validate: async () => { validations++; return { ttlMs: 60_000 }; } };
  const { client, count } = await serve(t, { [SESSION]: session() }, { now: () => now, integration });
  await client.ensure();
  now += 50_000;
  await client.ensure();
  assert.deepEqual([count(SESSION), validations], [1, 2]);
});

test('a failed session can be tried again by a later call', async (t) => {
  const { client, count } = await serve(t, { [SESSION]: (_, n) => (n === 1 ? { status: 500, json: {} } : session()) });
  await fails(Promise.all([client.ensure(), client.ensure()]), { code: 'http_error', status: 500 });
  assert.equal(count(SESSION), 1);
  await client.ensure();
  assert.equal(count(SESSION), 2);
});

test('a 401 replaces the session once', async (t) => {
  const { client, requests, count } = await serve(t, {
    [SESSION]: (_, n) => session(`token-${n}`),
    [SEARCH]: ({ headers }) => (headers['x-session'] === 'token-1' ? { status: 401, json: {} } : { json: { items: [] } }),
  });
  await Promise.all([client.call('POST', SEARCH, { q: 'a' }), client.call('POST', SEARCH, { q: 'b' })]);
  assert.equal(count(SESSION), 2, 'both callers share the new session');
  assert.equal(requests.at(-1).headers['x-session'], 'token-2');

  const refused = await serve(t, { [SESSION]: session(), [SEARCH]: { status: 401, json: {} } });
  await fails(refused.client.search({ q: 'x' }), { code: 'http_error', status: 401 });
  assert.deepEqual([refused.count(SESSION), refused.count(SEARCH)], [2, 2]);
});

test('a blocked request is not retried', async (t) => {
  const blocked = { status: 403, json: { error: 'forbidden', message: 'SENTINEL' }, headers: { 'set-cookie': 'id=SENTINEL' } };
  const first = await serve(t, { [SESSION]: blocked });
  await fails(first.client.search({ q: 'x' }), { code: 'http_error', status: 403, reason: 'forbidden' });
  assert.equal(first.requests.length, 1);

  const second = await serve(t, { [SESSION]: session(), [SEARCH]: blocked });
  await fails(second.client.search({ q: 'x' }), { code: 'http_error', status: 403 });
  assert.equal(second.count(SEARCH), 1);
});

test('error reasons that could be secret are left out', async (t) => {
  for (const error of [KEY, 'Token SENTINEL', { code: 'SENTINEL' }, ['SENTINEL'], 'a'.repeat(41), null]) {
    const { client } = await serve(t, { [SESSION]: { status: 403, json: { error } } });
    await fails(client.ensure(), { status: 403, reason: undefined, message: 'the server returned status 403' });
  }
  // A token made only of letters looks like a reason, so it is compared as well.
  const { client } = await serve(t, { [SESSION]: session('letters'), [SEARCH]: { status: 403, json: { error: 'letters' } } });
  await fails(client.search({ q: 'x' }), { reason: undefined });
});

test('rate limits stop further requests until they reset', async (t) => {
  for (const [answer, pause, firstFails] of [
    [{ status: 429, headers: { 'ratelimit-reset': '30', 'retry-after': '5' }, json: {} }, 30_000, true],
    [{ status: 429, headers: { 'retry-after': '5' }, json: {} }, 5_000, true],
    [{ status: 429, json: {} }, 60_000, true],
    [{ headers: { 'ratelimit-remaining': '0', 'ratelimit-reset': '7' }, json: { items: [] } }, 7_000, false],
  ]) {
    let now = 1_000_000;
    const { client, count } = await serve(t, { [SESSION]: session(), [SEARCH]: answer }, { now: () => now });
    if (firstFails) await fails(client.search({ q: 'x' }), { code: 'rate_limited' });
    else await client.search({ q: 'x' });
    now += pause - 1;
    await fails(client.search({ q: 'x' }), { code: 'rate_limited' });
    assert.equal(count(SEARCH), 1);
    now += 1;
    await client.search({ q: 'x' }).catch(() => {});
    assert.equal(count(SEARCH), 2);
  }
});

test('broken responses and connections', async (t) => {
  for (const [answer, code] of [
    [{ body: '' }, 'invalid_response'],
    [{ body: '{"items":["SENTINEL"' }, 'invalid_response'],
    [{ json: null }, 'invalid_response'],
    [{ json: { items: 'SENTINEL' } }, 'invalid_response'],
    [{ status: 302, headers: { location: '/?t=SENTINEL' }, body: '' }, 'http_error'],
    [{ headers: { 'content-type': 'application/x-protobuf' }, body: 'SENTINEL' }, 'unsupported'],
    ['drop', 'network'],
    ['hang', 'timeout'],
  ]) {
    const { client, count } = await serve(t, { [SESSION]: session(), [SEARCH]: answer }, { timeoutMs: 500 });
    await fails(client.search({ q: 'x' }), { code });
    assert.equal(count(SEARCH), 1, code);
  }
  for (const json of [{}, { token: '' }, { token: 'SENTINEL\n', ttlMs: 1 }, { token: 'SENTINEL' }, { token: 'SENTINEL', ttlMs: 0 }]) {
    const { client } = await serve(t, { [SESSION]: { json } });
    await fails(client.ensure(), { code: 'invalid_response' });
  }
});

test('signing and decoding go through the integration', async (t) => {
  const signed = [];
  const integration = {
    validate: async () => ({ ttlMs: Infinity }),
    sign: (request) => { signed.push(request); return { 'x-synthetic': 'signed' }; },
    decode: (bytes, type) => ({ items: [new TextDecoder().decode(bytes), type] }),
  };
  const answer = { headers: { 'content-type': 'application/x-protobuf' }, body: 'bytes' };
  const { client, requests } = await serve(t, { [SESSION]: session(), [SEARCH]: answer, '/api/v1/typeahead': answer }, { integration });
  assert.deepEqual((await client.search({ q: 'x' })).items, ['bytes', 'Resp']);
  assert.deepEqual(await client.typeahead('x'), ['bytes', 'TA']);
  assert.deepEqual(signed[0], { method: 'POST', path: SEARCH, token: TOKEN });
  assert.deepEqual(requests.map((r) => r.headers['x-synthetic']), [undefined, 'signed', 'signed']);
});

test('arguments are checked before anything is sent', async (t) => {
  const { client, requests } = await serve(t, {});
  for (const params of [undefined, {}, { q: ' ' }, { q: 'x', place_id: 1 }, { place_id: null }, { cursor: 'x' }]) {
    await fails(client.search(params), { code: 'invalid_argument' });
  }
  await fails(client.searchMore(), { code: 'invalid_argument' });
  await fails(client.typeahead(' # '.trim()), { code: 'invalid_argument' });
  assert.equal(requests.length, 0);
});

test('a slow old search does not change the cursor of a newer one', async (t) => {
  let release;
  const held = new Promise((resolve) => { release = resolve; });
  const { client, requests } = await serve(t, {
    [SESSION]: session(),
    [SEARCH]: async ({ body }) => {
      const { q } = JSON.parse(body);
      if (q === 'old') await held;
      return { json: { items: [], next_cursor: `cursor-${q}` } };
    },
  });
  const old = client.search({ q: 'old' });
  await client.search({ q: 'new' });
  release();
  await old;
  await client.searchMore();
  assert.deepEqual(JSON.parse(requests.at(-1).body), { q: 'new', cursor: 'cursor-new' });
});
