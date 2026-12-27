import { validateSessionInBrowser } from './vm.js';
import { chirp } from './state.js';
import {decodeWithSchema} from './decode_proto.js'

export async function createSession(baseUrl, testerKey = "") {
  chirp.baseUrl = baseUrl.replace(/\/$/, "");
  chirp.testerKey = testerKey;

  const headers = testerKey ? { "x-tester": testerKey } : {};
  const res = await fetch(`${chirp.baseUrl}/api/v1/session`, {
    method: "POST",
    headers,
  });
  const data = await res.json();

  chirp.token = data.token;
  chirp.seq = 0;
  chirp.sessionExpiresAt = Date.now() + (data.ttlMs ?? 1200000);
  return data;
}

function isHtmlError(res, rawText) {
  const ct = (res.headers.get("content-type") || "").toLowerCase();
  const trimmed = rawText.trimStart().toLowerCase();
  return !res.ok && (ct.includes("text/html") || trimmed.startsWith("<!doctype html") || trimmed.startsWith("<html"));
}

export async function signedRequest(method, path, { protoType = null, body = null, page } = {}) {
  const ensureValid = async () => {
    if (!chirp.validUntil || Date.now() >= chirp.validUntil) {
      await validateSession(page);
    }
  };

  await ensureValid();

  const attempt = async () => {
    const upperMethod = method.toUpperCase();
    const ts = String(Date.now());
    const seq = String(++chirp.seq);

    const sig = await page.evaluate(
      ({ chirpState, m, u, t }) => {
        const boot = window.__chirpBoot;
        if (!boot || !boot.script || boot.token !== chirpState.token) {
          throw new Error("No matching boot script on window for this token");
        }
        return boot.script.sign(m, u, String(t), String(chirpState.seq), chirpState.token);
      },
      { chirpState: { token: chirp.token, seq: Number(seq) }, m: upperMethod, u: path, t: ts }
    );

    const headers = {
      ...chirp.headers,
      "x-ts": ts,
      "x-seq": seq,
      "x-sig": sig,
      ...(body != null ? { "content-type": "application/json" } : {}),
    };

    const res = await fetch(`${chirp.baseUrl}${path}`, {
      method: upperMethod,
      headers,
      ...(body != null ? { body: typeof body === "string" ? body : JSON.stringify(body) } : {}),
    });

    const ct = (res.headers.get("content-type") || "").toLowerCase();
    if (protoType && ct.includes("protobuf") && res.ok) {
      const bytes = new Uint8Array(await res.arrayBuffer());
      return { ok: true, data: decodeWithSchema(bytes, protoType, chirp.schema) };
    }

    const text = await res.text();
    if (isHtmlError(res, text)) return { ok: false, reason: `HTML ${res.status}` };
    if (!res.ok) throw new Error(`HTTP ${res.status}: ${text.slice(0, 200)}`);
    return { ok: true, data: JSON.parse(text) };
  };

  let first = await attempt();
  if (first.ok) return first.data;

  chirp.validUntil = 0;
  await ensureValid();
  const second = await attempt();
  if (!second.ok) throw new Error(`Failed after re-validation (${second.reason})`);
  return second.data;
}

export async function validateSession(page) {
  const inputJson = {
    baseUrl: chirp.baseUrl,
    testerKey: chirp.testerKey,
    token: chirp.token,
    seq: chirp.seq,
  };

  const result = await page.evaluate(validateSessionInBrowser, inputJson);

  chirp.token = result.token;
  chirp.seq = result.seq;
  chirp.edge = result.edge;
  chirp.headers = result.headers ?? {};
  chirp.schema = result.schema ?? { PL: null, PT: 0 };
  chirp.validUntil = result.validUntil;
  return result;
}