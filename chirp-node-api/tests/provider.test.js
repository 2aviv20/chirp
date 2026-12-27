import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { decodeWithSchema } from '../src/decode_proto.js';

const fixtures = JSON.parse(readFileSync(new URL('../recordings.json', import.meta.url), 'utf8'));

function decode(key) {
  const { body, decoder } = fixtures.recordings[key];
  const { schema: PL, epoch: PT } = fixtures.decoders[decoder];
  return decodeWithSchema(Buffer.from(body, 'base64'), key.startsWith('GET ') ? 'TA' : 'Resp', { PL, PT });
}

test('all 34 archived responses decode with their paired schema', () => {
  const keys = Object.keys(fixtures.recordings);
  assert.equal(keys.length, 34);
  let empty = 0;
  for (const key of keys) {
    const { items } = decode(key);
    assert.ok(Array.isArray(items));
    if (!items.length) empty++;
    const field = key.startsWith('GET ') ? 'label' : 'text';
    assert.ok(items.every(item => item.id && item[field]));
  }
  assert.equal(empty, 2);
});

test('Amsterdam lookup preserves the exact recorded fields', () => {
  const result = decode('GET /api/v1/typeahead {"q": "amsterdam"}');
  assert.deepEqual(result.items, [{ id: 120, label: 'Amsterdam', type: 'place', count: 257 }]);
});

test('truncated protobuf fields are rejected', () => {
  for (const bytes of [[128], [9, 0], [10, 3, 0]]) {
    assert.throws(() => decodeWithSchema(Uint8Array.from(bytes), 'TA', { PL: {} }), /Truncated/);
  }
});
