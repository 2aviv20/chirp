import Fastify from 'fastify';
import { collectPages, PaginationError } from './pagination.js';

const query = {
  type: 'object',
  required: ['q'],
  additionalProperties: false,
  properties: { q: { type: 'string' } }
};

export function buildApp(handlers = {}) {
  const app = Fastify({
    exposeHeadRoutes: false,
    ajv: { customOptions: { coerceTypes: false, removeAdditional: false } }
  });

  function register(path, handler, paginate = false) {
    app.get(path, { schema: { querystring: query } }, async (request, reply) => {
      if (typeof handler !== 'function') {
        return reply.code(503).send({ error: 'handler_unavailable' });
      }
      try {
        const { q } = request.query;
        const data = paginate ? await collectPages(handler, q) : await handler(q);
        if (data === undefined) return reply.code(502).send({ error: 'missing_response' });
        return reply.send(data);
      } catch (error) {
        if (error instanceof PaginationError) {
          return reply.code(502).send({ error: error.message });
        }
        return reply.code(502).send({ error: 'request_failed' });
      }
    });
  }

  register('/api/v1/typeahead', handlers.lookup);
  register('/api/v1/search/posts', handlers.searchPosts, true);
  return app;
}
