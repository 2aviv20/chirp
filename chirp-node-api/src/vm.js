export async function validateSessionInBrowser(stateJson) {
  const baseUrl = stateJson.baseUrl.replace(/\/$/, "");
  const token = stateJson.token;
  let seq = stateJson.seq ?? 0;

  const baseHeaders = {
    "x-session": token,
    ...(stateJson.testerKey ? { "x-tester": stateJson.testerKey } : {}),
  };

  const bootCode = await (await fetch(`${baseUrl}/api/v1/boot`, { headers: baseHeaders })).text();
  const script = (0, eval)(bootCode);
  window.__chirpBoot = { token, script };

  const plMatch = bootCode.match(/var\s+PL\s*=\s*(\{[\s\S]*?\})\s*,\s*PK\s*=/);
  const ptMatch = bootCode.match(/\bPT\s*=\s*(\d+)/);
  const schema = {
    PL: plMatch ? (0, eval)(`(${plMatch[1]})`) : null,
    PT: ptMatch ? Number(ptMatch[1]) : 0,
  };

  const ch = await (await fetch(`${baseUrl}/api/v1/challenge`, { headers: baseHeaders })).json();
  const pow = script.pow(ch.nonce, ch.bits);
  const device = script.device();
  const proof = script.proof(ch.nonce, pow, device);

  const path = "/api/v1/validate";
  const ts = String(Date.now());
  seq += 1;

  const validateHeaders = {
    ...baseHeaders,
    "content-type": "application/json",
    "x-ts": ts,
    "x-seq": String(seq),
    "x-sig": script.sign("POST", path, ts, String(seq), token),
    ...(script.edge ? { "x-edge-key": script.edge } : {}),
  };

  const v = await (
    await fetch(`${baseUrl}${path}`, {
      method: "POST",
      headers: validateHeaders,
      body: JSON.stringify({ nonce: ch.nonce, pow, proof, device }),
    })
  ).json();

  const headers = {
    "x-session": token,
    ...(stateJson.testerKey ? { "x-tester": stateJson.testerKey } : {}),
    ...(script.edge ? { "x-edge-key": script.edge } : {}),
  };

  return {
    token,
    seq,
    edge: script.edge ?? null,
    headers,
    schema,
    validUntil: Date.now() + (v.ttlMs ?? 150000),
    validation: v,
  };
}

export function signInVm(chirpState, method, path, ts) {
  const boot = window.__chirpBoot;
  if (!boot || !boot.script || boot.token !== chirpState.token) {
    throw new Error("No matching boot script on window for this token");
  }
  return boot.script.sign(
    method,
    path,
    String(ts),
    String(chirpState.seq),
    chirpState.token
  );
}