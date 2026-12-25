// The proxies here are local servers that refuse every tunnel, so nothing
// reaches the live service. Names and passwords are invented.
import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { inspect } from 'node:util';

import { ChirpClient, loadConfig } from '../src/client.js';

const LIVE = 'https://chirp.clerix.io';
const KEY = 'dummy-key-SENTINEL';

function configWith(t, text) {
  const dir = mkdtempSync(join(tmpdir(), 'chirp-proxies-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'list.txt');
  writeFileSync(file, text);
  return loadConfig({ TESTER_KEY: KEY, CHIRP_BASE_URL: LIVE, CHIRP_PROXY_FILE: file });
}

const answer = (status, json, headers = {}) => ({ status, headers, bytes: Buffer.from(JSON.stringify(json)) });
const POOL = 'a.test:1:u:SENTINEL\nb.test:2:u:SENTINEL\nc.test:3:u:SENTINEL\n';
const integration = { validate: async () => ({ ttlMs: Infinity }), sign: () => ({}) };

test('the proxy file is checked and its contents stay hidden', (t) => {
  const config = configWith(t, '# comment\r\n\r\n192.0.2.1:80:user:p@ss:SENTINEL\r\n');
  assert.deepEqual(config.proxies.map((proxy) => proxy.reveal()), ['http://user:p%40ss%3ASENTINEL@192.0.2.1:80']);
  for (const text of [inspect(config, { showHidden: true, depth: 9 }), JSON.stringify(config), inspect(new ChirpClient(config), { showHidden: true, depth: 9 })]) {
    assert.doesNotMatch(text, /SENTINEL|192\.0\.2\.1/);
  }
  for (const text of ['', '# only a comment', 'SENTINEL', 'host:0:u:SENTINEL', 'host:70000:u:SENTINEL', 'host:80:SENTINEL', 'http://host:80:u:SENTINEL']) {
    assert.throws(() => configWith(t, text), (error) => error.code === 'invalid_config' && !error.message.includes('SENTINEL'), text);
  }
  assert.throws(() => loadConfig({ TESTER_KEY: KEY, CHIRP_BASE_URL: LIVE, CHIRP_PROXY_FILE: 'missing-file' }), { code: 'invalid_config' });
  assert.deepEqual(loadConfig({ TESTER_KEY: KEY, CHIRP_PROXY_FILE: 'missing-file' }).proxies, [], 'local use ignores proxies');
});

test('each proxy gets a tunnel request with its own login and without the key', async (t) => {
  const seen = [];
  const lines = [];
  for (const name of ['first', 'second']) {
    const proxy = createServer().on('connect', (req, socket) => {
      const login = Buffer.from(req.headers['proxy-authorization'].replace('Basic ', ''), 'base64').toString();
      seen.push([name, req.url, login]);
      assert.doesNotMatch(JSON.stringify(req.headers), /dummy-key/);
      socket.end('HTTP/1.1 502 Bad Gateway\r\n\r\n');
    });
    await new Promise((resolve) => proxy.listen(0, '127.0.0.1', resolve));
    t.after(() => proxy.close());
    lines.push(`127.0.0.1:${proxy.address().port}:${name}:p@ss`);
  }
  const client = new ChirpClient(configWith(t, lines.join('\n')));
  for (let i = 0; i < 3; i++) await assert.rejects(client.ensure(), { code: 'network' });
  assert.deepEqual(seen, [
    ['first', 'chirp.clerix.io:443', 'first:p@ss'],
    ['second', 'chirp.clerix.io:443', 'second:p@ss'],
    ['first', 'chirp.clerix.io:443', 'first:p@ss'],
  ]);
});

test('a session keeps its proxy, and the next session gets the next one', async (t) => {
  let now = 0;
  const used = [];
  const send = async (url, { agent }) => {
    used.push([url.split('/').at(-1), agent.options.proxyEnv.HTTPS_PROXY.at(-1)]);
    return url.endsWith('session') ? answer(201, { token: 'synthetic', ttlMs: 60_000 }) : answer(200, { items: [] });
  };
  const client = new ChirpClient(configWith(t, POOL), { now: () => now, send, integration });
  for (let i = 0; i < 4; i++) {
    await client.search({ q: 'x' });
    await client.search({ q: 'y' });
    now += 60_000;
  }
  assert.deepEqual(used, ['1', '2', '3', '1'].flatMap((port) => [['session', port], ['posts', port], ['posts', port]]));
});

test('a refusal or a rate limit does not change the proxy', async (t) => {
  for (const [status, code] of [[403, 'http_error'], [429, 'rate_limited']]) {
    let now = 0;
    const used = new Set();
    const send = async (_, { agent }) => { used.add(agent); return answer(status, { error: 'forbidden' }); };
    const client = new ChirpClient(configWith(t, POOL), { now: () => now, send });
    for (let i = 0; i < 3; i++) {
      await assert.rejects(client.ensure(), { code });
      now += 3_600_000;
    }
    assert.equal(used.size, 1, `${status}`);
  }
});

test('a proxy that fails during a session is left behind', async (t) => {
  const used = [];
  let broken = true;
  const send = async (url, { agent }) => {
    used.push(agent.options.proxyEnv.HTTPS_PROXY.at(-1));
    if (url.endsWith('session')) return answer(201, { token: 'synthetic', ttlMs: 1_200_000 });
    if (broken) { broken = false; throw Object.assign(new Error('failed'), { code: 'network' }); }
    return answer(200, { items: [] });
  };
  const client = new ChirpClient(configWith(t, POOL), { send, integration });
  await assert.rejects(client.search({ q: 'x' }), { code: 'network' });
  assert.deepEqual(used, ['1', '1'], 'the failed request is not sent again');
  await client.search({ q: 'x' });
  assert.deepEqual(used, ['1', '1', '2', '2']);
});

test('a proxy that never answers is given up on', { timeout: 5000 }, async (t) => {
  let closed;
  const gone = new Promise((resolve) => { closed = resolve; });
  const proxy = createServer().on('connect', (_, socket) => { socket.on('error', () => {}).on('end', () => { socket.end(); closed(); }).resume(); });
  await new Promise((resolve) => proxy.listen(0, '127.0.0.1', resolve));
  t.after(() => proxy.close());
  const client = new ChirpClient(configWith(t, `127.0.0.1:${proxy.address().port}:u:p`), { timeoutMs: 300 });
  await assert.rejects(client.ensure(), { code: 'timeout' });
  await gone; // an open connection would keep the program running
});
