import { loadEnvFile } from 'node:process';

try {
  loadEnvFile(new URL('../.env', import.meta.url));
} catch (error) {
  if (error.code !== 'ENOENT') throw error;
}

export const settings = Object.freeze({
  port: Number(process.env.PORT ?? 8007),
  baseUrl: (process.env.CHIRP_BASE_URL ?? 'https://chirp.clerix.io').replace(/\/+$/, ''),
  testerKey: (process.env.TESTER_KEY ?? '').trim(),
  debug: ['1', 'true', 'yes', 'on'].includes((process.env.CHIRP_DEBUG ?? '').toLowerCase())
});
