import test from 'node:test';
import assert from 'node:assert/strict';
import { buildApp } from '../src/app.js';

function setup(t, searchPosts) {
  const app = buildApp({ searchPosts });
  t.after(() => app.close());
  return q => app.inject({ url: '/api/v1/search/posts', query: { q } });
}

test('parallel searches keep independent chains even with the same cursor values', async t => {
  const search = setup(t, async (q, cursor) => {
    await new Promise(resolve => setImmediate(resolve));
    if (cursor === undefined) return { items: [q + '1'], next_cursor: 'same' };
    if (cursor === 'same') return { items: [], next_cursor: 'last' };
    if (cursor === 'last') return { items: [q + '3'], next_cursor: '' };
    throw new Error('unexpected cursor');
  });
  const queries = ['amsterdam', 'new york', 'amsterdam'];
  const responses = await Promise.all(queries.map(search));
  responses.forEach((r, i) => {
    assert.equal(r.statusCode, 200);
    assert.deepEqual(r.json(), {
      items: [queries[i] + '1', queries[i] + '3'],
      returned: 2, total: 2, pages: 3, next_cursor: null
    });
  });
});

test('a valid empty search finishes in one page', async t => {
  const search = setup(t, () => ({ items: [], total: 0 }));
  assert.deepEqual((await search('empty')).json(), {
    items: [], total: 0, returned: 0, pages: 1, next_cursor: null
  });
});

test('a cursor cycle stops without returning partial success', async t => {
  const cursors = ['a', 'b', 'a'];
  const search = setup(t, () => ({ items: [1], next_cursor: cursors.shift() }));
  const response = await search('cycle');
  assert.equal(response.statusCode, 502);
  assert.deepEqual(response.json(), { error: 'repeated_cursor' });
  assert.equal(cursors.length, 0);
});

test('missing, malformed and failed later pages do not return partial results', async t => {
  const search = setup(t, (q, cursor) => {
    if (!cursor) return { items: [1], next_cursor: 'next' };
    if (q === 'missing') return undefined;
    if (q === 'malformed') return {};
    if (q === 'invalid') return { items: [], next_cursor: 17 };
    throw new Error('private details');
  });
  for (const [q, error] of Object.entries({
    missing: 'missing_response', malformed: 'invalid_page',
    invalid: 'invalid_cursor', failed: 'request_failed'
  })) {
    const response = await search(q);
    assert.equal(response.statusCode, 502);
    assert.deepEqual(response.json(), { error });
  }
});
