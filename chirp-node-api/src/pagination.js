export class PaginationError extends Error {}

// Each invocation owns its cursor chain, including concurrent searches for the same q.
export async function collectPages(searchPosts, q) {
  const items = [];
  const seenCursors = new Set();
  let cursor;
  let pages = 0;
  let first;
  let total;

  do {
    const page = pages === 0 ? await searchPosts(q) : await searchPosts(q, cursor);
    if (page === undefined) throw new PaginationError('missing_response');
    if (!Array.isArray(page?.items)) throw new PaginationError('invalid_page');

    first ??= page;
    total ??= page.total;
    pages++;
    for (const item of page.items) items.push(item);

    cursor = page.next_cursor;
    if (cursor == null || cursor === '') break;
    if (typeof cursor !== 'string') throw new PaginationError('invalid_cursor');
    if (seenCursors.has(cursor)) throw new PaginationError('repeated_cursor');
    seenCursors.add(cursor);
  } while (true);

  return { ...first, items, total: total ?? items.length, returned: items.length,
    pages, next_cursor: null };
}
