import http from 'node:http';
import https from 'node:https';

import { ChirpError } from './errors.js';

/** An agent that sends HTTPS requests through one proxy. The proxy sees only the host name. */
export function proxyAgent(proxyUrl, timeoutMs) {
  // The request signal does not cover opening the tunnel, so the agent has the limit too.
  return new https.Agent({ keepAlive: true, timeout: timeoutMs, proxyEnv: { HTTPS_PROXY: proxyUrl } });
}

/** Sends one request and returns { status, headers, bytes }. Never follows a redirect or retries. */
export async function send(url, { method, headers, body, agent, timeoutMs }) {
  const signal = AbortSignal.timeout(timeoutMs);
  try {
    const response = await new Promise((resolve, reject) => {
      signal.addEventListener('abort', () => reject(signal.reason), { once: true });
      const { request } = url.startsWith('https:') ? https : http;
      request(url, { method, headers, agent, signal }, resolve).on('error', reject).end(body);
    });
    const chunks = [];
    for await (const chunk of response) chunks.push(chunk);
    return { status: response.statusCode, headers: response.headers, bytes: Buffer.concat(chunks) };
  } catch {
    // The original error is dropped because it may quote a header or a proxy.
    if (signal.aborted) throw new ChirpError('timeout', 'the server did not answer in time');
    throw new ChirpError('network', 'the request failed before a complete response arrived');
  }
}
