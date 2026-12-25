// Runs the client against the real mock server. Needs Go: set GO to the go
// program if it is not on PATH. Without Go, these tests are reported as skipped.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { after, before, test } from 'node:test';

import { ChirpClient, loadConfig } from '../src/client.js';

const go = process.env.GO || 'go';
let skip = false;
try { execFileSync(go, ['version'], { stdio: 'ignore' }); } catch { skip = 'Go was not found'; }

const root = join(import.meta.dirname, '..');
let dir;
let binary;
before(() => {
  if (skip) return;
  dir = mkdtempSync(join(tmpdir(), 'chirp-mock-'));
  binary = join(dir, 'mockserver.exe');
  execFileSync(go, ['build', '-o', binary, './cmd/mockserver'], { cwd: join(root, '..', 'chirp-mock-server') });
});
after(() => { if (dir) rmSync(dir, { recursive: true, force: true, maxRetries: 10 }); });

async function start(t, ...flags) {
  const { TESTER_KEY, ...env } = process.env; // the server must not see a real key
  const server = spawn(binary, ['-port', '0', '-fixtures', join(root, 'testdata', 'mock'), ...flags], { env, stdio: ['ignore', 'ignore', 'pipe'] });
  t.after(async () => { server.kill(); await once(server, 'exit'); });
  for await (const line of createInterface({ input: server.stderr })) {
    const url = line.match(/url=(\S+)/)?.[1];
    if (url) {
      server.stderr.resume();
      return new ChirpClient(loadConfig({ TESTER_KEY: 'dummy-key', CHIRP_BASE_URL: url }), { timeoutMs: 1000 });
    }
  }
  throw new Error('the mock server did not start');
}

test('lookup, search and paging', { skip }, async (t) => {
  const client = await start(t);
  const [place] = await client.typeahead('exampleville');
  assert.deepEqual(place, { id: 1, label: 'Exampleville', type: 'place', count: 5 });
  assert.equal((await client.typeahead('שלום'))[0].id, 2);

  const ids = [];
  let page = await client.search({ place_id: place.id });
  assert.equal(page.total, place.count);
  for (;;) {
    ids.push(...page.items.map((post) => post.id));
    if (!page.hasMore) break;
    page = await client.searchMore();
  }
  assert.deepEqual(ids, [107, 106, 105, 103, 101]);
  await assert.rejects(client.searchMore(), { code: 'invalid_argument' });

  assert.equal((await client.search({ hashtag_id: 4 })).total, 1);
  assert.equal((await client.search({ q: 'quiet morning' })).total, 2);
  assert.deepEqual(await client.search({ q: 'nothing' }), { items: [], total: 0, hasMore: false });
});

for (const [flags, expected] of [
  [['-mode', 'error'], { code: 'http_error', status: 500 }],
  [['-status', '403'], { code: 'http_error', status: 403 }],
  [['-status', '429'], { code: 'rate_limited' }],
  [['-mode', 'empty'], { code: 'invalid_response' }],
  [['-mode', 'malformed'], { code: 'invalid_response' }],
  [['-mode', 'timeout'], { code: 'timeout' }],
]) {
  test(`mock ${flags.join(' ')}`, { skip }, async (t) => {
    await assert.rejects((await start(t, ...flags)).search({ q: 'x' }), expected);
  });
}
