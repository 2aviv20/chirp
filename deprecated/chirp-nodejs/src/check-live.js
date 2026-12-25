// Sends one session request to the live service and reports the outcome.
// It never retries and never prints the key or the token.
import { ChirpClient, loadConfig } from './client.js';
import { LIVE_URL } from './config.js';

const start = Date.now();
try {
  const config = loadConfig({ ...process.env, CHIRP_BASE_URL: LIVE_URL });
  console.log(config.proxies.length ? `Using the first of ${config.proxies.length} proxies.` : 'Connecting directly.');
  const client = new ChirpClient(config);
  await client.ensure();
} catch (error) {
  // With the live service, "unsupported" is only thrown after a session was opened.
  const opened = error.code === 'unsupported';
  console.log(opened ? 'SESSION OPENED: the service accepted the key and this client.' : 'NO SESSION');
  console.log(`${error.code}: ${error.message} (${Date.now() - start} ms)`);
  process.exitCode = opened ? 0 : 1;
}
