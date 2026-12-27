import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildApp } from '../src/app.js';

function setup(t, handlers) {
  const app = buildApp(handlers);
  t.after(() => app.close());
  return app;
}

test('GET routes preserve the decoded query and only search collects pages', async t => {
  const app = setup(t, {
    lookup: q => ({ items: [{ label: q, count: 0 }] }),
    searchPosts: async (q, cursor) => cursor === undefined
      ? { items: [{ text: q }], next_cursor: 'next', total: 2 }
      : { items: [{ text: q, cursor }], next_cursor: null }
  });
  const q = ' #a & b + עיר ';
  const url = '?q=' + encodeURIComponent(q);
  const suggestions = await app.inject('/api/v1/typeahead' + url);
  assert.equal(suggestions.statusCode, 200);
  assert.deepEqual(suggestions.json(), { items: [{ label: q, count: 0 }] });
  const posts = await app.inject('/api/v1/search/posts' + url);
  assert.equal(posts.statusCode, 200);
  assert.deepEqual(posts.json(), {
    items: [{ text: q }, { text: q, cursor: 'next' }],
    next_cursor: null, total: 2, returned: 2, pages: 2
  });
});

test('missing, repeated and extra parameters are rejected', async t => {
  const app = setup(t);
  for (const suffix of ['', '?q=x&q=y', '?q=x&type=user']) {
    assert.equal((await app.inject('/api/v1/typeahead' + suffix)).statusCode, 400);
  }
  assert.equal((await app.inject({ method: 'POST', url: '/api/v1/search/posts' })).statusCode, 404);
});

test('no implicit recording fallback', async t => {
  const app = setup(t);
  for (const path of ['typeahead', 'search/posts']) {
    const response = await app.inject('/api/v1/' + path + '?q=amsterdam');
    assert.equal(response.statusCode, 503);
    assert.equal(response.json().error, 'handler_unavailable');
  }
});

test('empty results are preserved and handler errors do not leak', async t => {
  const app = setup(t, {
    lookup: () => ({ items: [] }),
    searchPosts: () => { throw new Error('private details'); }
  });
  assert.deepEqual((await app.inject('/api/v1/typeahead?q=x')).json(), { items: [] });
  const r = await app.inject('/api/v1/search/posts?q=x');
  assert.equal(r.statusCode, 502);
  assert.deepEqual(r.json(), { error: 'request_failed' });
});
