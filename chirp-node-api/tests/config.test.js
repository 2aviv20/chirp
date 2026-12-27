import test from 'node:test';
import assert from 'node:assert/strict';
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';

test('project .env is optional and shell values win', t => {
  const root = mkdtempSync(join(tmpdir(), 'chirp-config-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  mkdirSync(join(root, 'src'));
  const modulePath = join(root, 'src', 'config.mjs');
  copyFileSync(new URL('../src/config.js', import.meta.url), modulePath);
  const script = `import { settings } from "${pathToFileURL(modulePath).href}";
    console.log(JSON.stringify({port: settings.port, debug: settings.debug,
      urlMatches: settings.baseUrl === 'https://example.invalid',
      keyMatches: settings.testerKey === 'dummy'}));`;
  function read(env = {}) {
    return JSON.parse(execFileSync(process.execPath, ['--input-type=module', '-e', script],
      { cwd: tmpdir(), env, encoding: 'utf8' }));
  }
  assert.equal(read().port, 8007);
  writeFileSync(join(root, '.env'),
    'PORT=9001\nCHIRP_BASE_URL=https://example.invalid///\nCHIRP_DEBUG=YES\nTESTER_KEY=" dummy "\n');
  assert.deepEqual(read(), {port: 9001, debug: true, urlMatches: true, keyMatches: true});
  const override = read({ PORT: '9002', CHIRP_DEBUG: '0' });
  assert.equal(override.port, 9002);
  assert.equal(override.debug, false);
});
