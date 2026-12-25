import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { ChirpError } from './errors.js';

export const LIVE_URL = 'https://chirp.clerix.io';

const PROXY_FILE = join(import.meta.dirname, '..', 'proxies.txt');

/** Holds a key or proxy so that logging or serialising the configuration hides it. */
export class Secret {
  #value;
  constructor(value) { this.#value = value; }
  reveal() { return this.#value; }
  toString() { return '[redacted]'; }
  toJSON() { return '[redacted]'; }
}

/** Reads TESTER_KEY (required), CHIRP_BASE_URL and CHIRP_PROXY_FILE (both optional) from env. */
export function loadConfig(env = process.env) {
  const key = env.TESTER_KEY;
  if (!key) throw new ChirpError('invalid_config', 'TESTER_KEY is not set');
  // Checked here because fetch quotes an invalid header value in its error.
  if (!/^[\x21-\x7e]+$/.test(key)) {
    throw new ChirpError('invalid_config', 'TESTER_KEY must be ASCII without spaces or line breaks');
  }
  const baseUrl = checkBaseUrl(env.CHIRP_BASE_URL || 'http://127.0.0.1:8081');
  return {
    baseUrl,
    testerKey: new Secret(key),
    // Requests to this computer never use a proxy.
    proxies: baseUrl === LIVE_URL ? loadProxies(env.CHIRP_PROXY_FILE) : [],
  };
}

/** Reads "host:port:username:password" lines. Without a file, connections are direct. */
function loadProxies(file) {
  let text;
  try {
    text = readFileSync(file || PROXY_FILE, 'utf8');
  } catch (error) {
    if (!file && error.code === 'ENOENT') return [];
    throw new ChirpError('invalid_config', 'the proxy file cannot be read');
  }
  const proxies = [];
  text.split(/\r?\n/).forEach((line, index) => {
    if (!line.trim() || line.startsWith('#')) return;
    const [, host, port, username, password] = line.trim().match(/^([\w.-]+):(\d{1,5}):([^:\s]+):(\S+)$/) ?? [];
    if (!host || port < 1 || port > 65535) {
      // The line is not quoted because it may hold a password.
      throw new ChirpError('invalid_config', `line ${index + 1} of the proxy file is not host:port:username:password`);
    }
    proxies.push(new Secret(`http://${encodeURIComponent(username)}:${encodeURIComponent(password)}@${host}:${port}`));
  });
  if (!proxies.length) throw new ChirpError('invalid_config', 'the proxy file has no proxies');
  return proxies;
}

/** Allows this computer and the live service, so that the key cannot go anywhere else. */
export function checkBaseUrl(text) {
  if (text === LIVE_URL) return LIVE_URL;
  let url;
  try { url = new URL(text); } catch { /* reported below */ }
  if (url?.protocol !== 'http:' || !['127.0.0.1', '[::1]', 'localhost'].includes(url.hostname) ||
      url.username || url.password || url.pathname !== '/' || url.search || url.hash) {
    throw new ChirpError('invalid_config', `the base URL must be ${LIVE_URL} or look like http://127.0.0.1:8081`);
  }
  return url.origin;
}
