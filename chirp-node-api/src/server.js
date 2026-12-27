import { buildApp } from './app.js';
import { settings } from './config.js';

const app = buildApp();
const url = await app.listen({ host: '127.0.0.1', port: settings.port });
console.log('CHIRP_DEBUG=' + Number(settings.debug));
console.log('Fastify listening at', url);
console.warn('No data handlers configured. Both routes return 503 for valid queries.');

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => app.close());
}
