# Chirp Research Notes

## Purpose

The goal was to build an API wrapper around `https://chirp.clerix.io` that:

1. Looks up places, hashtags, and people and returns their IDs.
2. Searches posts using those IDs and supported filters.
3. Handles the required lookup and search throughput.
4. Returns clean, consistent JSON.

The tester key is intentionally not recorded in these notes. It must be read
from the `TESTER_KEY` environment variable.

## Evidence sources

Research used three sources:

- `network_har/*.har`: captured browser requests, headers, request bodies, and
  responses.
- `web_files/app.js`: the frontend call graph and route usage.
- `web_files/index.html`: UI behavior, supported search choices, and visible
  application structure.

The site was also inspected with browser DevTools, especially the Network and
Sources panels. The `/api/v1/boot` response was inspected as JavaScript rather
than treated as ordinary JSON.

## Recommended research method

The most useful way to document this type of protocol is chronological:

```text
evidence → observation → hypothesis → test → result → implementation decision
```

This avoids confusing a captured fact with an inference. For example, the HAR
proves that a response is protobuf; the boot script proves which decoder and
schema should be used; a successful replay tests whether the interpretation is
correct.

## Step 1: Read the tester guide

The guide established the requirements:

- 20 lookups per second.
- 5 searches per second.
- All lookup categories, not only places.
- Search filters and pagination.
- A git repository containing source, run instructions, and research notes.
- The tester key must come from an environment variable.

The guide also authorized normal HTTPS requests and the supplied proxy pool.
No attacks, scanning, or exploit attempts were used.

## Step 2: Inspect the frontend source

`web_files/app.js` revealed the frontend state and call graph:

```javascript
const st = {
  token: null,
  script: null,
  seq: 0,
  validUntil: 0,
  cursor: null,
  params: null,
  busy: null
};
```

The `raw()` function adds `x-tester`, `x-session`, and, for signed requests,
`x-ts`, `x-seq`, `x-edge-key`, and `x-sig`.

The `ensure()` function initializes or refreshes the session. The `call()`
function sends signed API requests and selects the protobuf decoder type based
on the URL:

```javascript
path.includes('typeahead') ? 'TA' : 'Resp'
```

The frontend also showed how results are used:

- A place selection becomes `{ place_id: item.id }`.
- A hashtag selection becomes `{ hashtag_id: item.id }`.
- A user or free-text search becomes `{ q: ... }`.
- The `next_cursor` value is used to load more posts.

### Evidence from `web_files/app.js`

The following sanitized excerpts were the main evidence used to reconstruct
the protocol.

#### Request headers and signing

```javascript
async function raw(method, path, { body, signed } = {}) {
  const headers = {};
  const tk = new URLSearchParams(location.search).get('t')
    || sessionStorage.getItem('tk');

  if (tk) {
    sessionStorage.setItem('tk', tk);
    headers['x-tester'] = tk;
  }

  if (st.token) headers['x-session'] = st.token;

  if (signed && st.script) {
    const ts = String(Date.now());
    const seq = String(++st.seq);

    headers['x-ts'] = ts;
    headers['x-seq'] = seq;
    if (st.script.edge) headers['x-edge-key'] = st.script.edge;
    headers['x-sig'] = st.script.sign(method, path, ts, seq, st.token);
  }

  if (body) headers['content-type'] = 'application/json';
  return fetch(path, { method, headers, body: body ? JSON.stringify(body) : undefined });
}
```

This proves two important details:

1. The query string is part of the signed `path`.
2. The sequence number increments for every signed request.

For example, the typeahead signature input is the complete path:

```text
GET | /api/v1/typeahead?q=amsterdam | timestamp | sequence | session-token
```

#### Session initialization and boot loading

```javascript
async function ensure() {
  if (st.busy) return st.busy;

  if (st.token && st.script && Date.now() < st.validUntil - 20000) {
    return;
  }

  st.busy = (async () => {
    if (!st.token) {
      const r = await raw('POST', '/api/v1/session');
      st.token = (await r.json()).token;
      st.script = null;
    }

    const boot = await raw('GET', '/api/v1/boot');
    st.script = (0, eval)(await boot.text());

    // Challenge, proof, validation, and expiry assignment follow here.
  })();

  try { await st.busy; }
  finally { st.busy = null; }
}
```

This establishes that `/api/v1/boot` is not a static asset. It is fetched at
runtime and evaluated into the object used by the rest of the application.

#### Challenge and validation

```javascript
const ch = await (await raw('GET', '/api/v1/challenge')).json();
const pow = st.script.pow(ch.nonce, ch.bits);
const device = st.script.device();
const proof = st.script.proof(ch.nonce, pow, device);

const v = await (await raw('POST', '/api/v1/validate', {
  body: { nonce: ch.nonce, pow, proof, device },
  signed: true
})).json();

st.validUntil = Date.now() + v.ttlMs;
```

This explains why the Python client must execute the current boot VM rather
than hardcode the proof or signature algorithm.

#### Protobuf response selection

```javascript
async function call(method, path, body) {
  await ensure();
  const r = await raw(method, path, { body, signed: true });

  if ((r.headers.get('content-type') || '').includes('protobuf')) {
    return st.script.decode(
      new Uint8Array(await r.arrayBuffer()),
      path.includes('typeahead') ? 'TA' : 'Resp'
    );
  }

  return r.json();
}
```

This is the direct reason the wrapper uses the boot VM's decoder for both
protobuf response types.

#### Typeahead and search behavior

```javascript
const { items } = await call(
  'GET',
  '/api/v1/typeahead?q=' + encodeURIComponent(q)
);
```

When a user selects a suggestion:

```javascript
if (it.type === 'place') {
  search({ place_id: it.id });
} else if (it.type === 'hashtag') {
  search({ hashtag_id: it.id });
} else {
  search({ q: it.label.replace('@', '') });
}
```

The search request and pagination are handled as follows:

```javascript
const d = await call('POST', '/api/v1/search/posts', {
  ...params,
  cursor: append ? st.cursor : undefined
});

st.cursor = d.next_cursor;
```

## Step 3: Map the remote request flow from HAR files

The Amsterdam capture showed this sequence:

```text
POST /api/v1/session
GET  /api/v1/boot
GET  /api/v1/challenge
POST /api/v1/validate
GET  /api/v1/typeahead?q=...
POST /api/v1/search/posts
```

### Concrete HAR evidence

The following examples are sanitized. Session tokens, tester keys, signatures,
and device fingerprints are intentionally replaced with placeholders.

#### Session request

```http
POST https://chirp.clerix.io/api/v1/session
x-tester: <tester-key>
```

Captured response shape:

```json
{
  "token": "<session-token>",
  "ttlMs": 1200000
}
```

#### Boot request

```http
GET https://chirp.clerix.io/api/v1/boot
x-tester: <tester-key>
x-session: <session-token>
```

Captured response metadata:

```text
HTTP status: 200
Content-Type: application/javascript
Response size: approximately 6.5 KB
```

The body is an IIFE that returns the runtime object used by `app.js`.

#### Challenge request

```http
GET https://chirp.clerix.io/api/v1/challenge
x-tester: <tester-key>
x-session: <session-token>
```

Captured response shape:

```json
{
  "nonce": "<nonce>",
  "bits": 16,
  "ttlMs": 20000
}
```

#### Validation request

```http
POST https://chirp.clerix.io/api/v1/validate
Content-Type: application/json
x-tester: <tester-key>
x-session: <session-token>
x-ts: <timestamp>
x-seq: 1
x-edge-key: <edge-key>
x-sig: <signature>
```

Body shape:

```json
{
  "nonce": "<nonce>",
  "pow": 76978,
  "proof": "<proof>",
  "device": {
    "platform": "Win32",
    "hw": 12,
    "mem": 32,
    "sw": 1920,
    "sh": 1080,
    "dpr": 1,
    "tz": -120,
    "lang": "en"
  }
}
```

Captured response shape:

```json
{
  "ok": true,
  "ttlMs": 150000
}
```

#### Typeahead request

```http
GET https://chirp.clerix.io/api/v1/typeahead?q=ams
x-tester: <tester-key>
x-session: <session-token>
x-ts: <timestamp>
x-seq: 2
x-edge-key: <edge-key>
x-sig: <signature>
```

Captured response metadata:

```text
HTTP status: 200
Content-Type: application/x-protobuf
Body encoding in HAR: base64
```

After decoding the protobuf with the current boot VM, the response has this
shape:

```json
{
  "items": [
    {
      "id": 120,
      "label": "Amsterdam",
      "count": 257,
      "type": "place"
    }
  ]
}
```

#### Search request

```http
POST https://chirp.clerix.io/api/v1/search/posts
Content-Type: application/json
x-tester: <tester-key>
x-session: <session-token>
x-ts: <timestamp>
x-seq: 5
x-edge-key: <edge-key>
x-sig: <signature>
```

Body:

```json
{
  "place_id": 120
}
```

Captured response metadata:

```text
HTTP status: 200
Content-Type: application/x-protobuf
Body encoding in HAR: base64
```

The response is passed to:

```javascript
st.script.decode(responseBytes, 'Resp')
```

### Session

`POST /api/v1/session` returns a session token. Later requests send it as
`x-session`.

### Boot

`GET /api/v1/boot` returns an IIFE containing the current client VM. It exports
functions with a stable public interface:

```text
decode
sign
pow
proof
device
edge
```

The internal function names, constants, transformation pipelines, and
protobuf field numbers are allowed to change between boot responses.

### Challenge and validation

`GET /api/v1/challenge` returns a nonce and difficulty. The boot VM calculates
the proof-of-work and client proof. Those values, together with a device
object, are submitted to `POST /api/v1/validate`.

Validation is time-limited. The captured responses showed a validation TTL of
approximately 150 seconds, while the session TTL was approximately 1,200
seconds. The browser therefore reuses a valid session and boot VM instead of
performing the full initialization for every lookup.

### Typeahead

`GET /api/v1/typeahead?q=...` returns `application/x-protobuf`. Its response is
decoded with the current boot VM using message type `TA`.

The decoded result contains items such as:

```json
{
  "id": 120,
  "label": "Amsterdam",
  "count": 257,
  "type": "place"
}
```

### Search

`POST /api/v1/search/posts` receives JSON such as:

```json
{"place_id": 120}
```

Its protobuf response is decoded with message type `Resp`. The response
contains post items, authors, places, metrics, timestamps, metadata, and a
possible `next_cursor`.

## Step 4: Understand dynamic protobuf decoding

At first, Base64 decoding followed by `blackboxprotobuf` was used to inspect
unknown payloads. That revealed useful values such as city names, hashtags,
and user handles, but it could not reliably identify field meanings.

The decisive discovery was the schema table inside the boot VM. One captured
boot response contained mappings like:

```javascript
"TA": { "23": ["items", "M:Item*"] },
"Item": {
  "5": ["id", "a"],
  "9": ["label", "s"],
  "11": ["count", "i"],
  "38": ["type", "s"]
}
```

This established that the correct solution is to execute the current boot VM
and call its decoder. A fixed Python protobuf schema would be fragile because
the field numbers and timestamp representation can change with a new boot.

## Step 5: Dead ends and lessons

### Hardcoded field mappings

Hardcoding the fields from one captured response appeared to work for one HAR,
but comparison of boot responses showed that the field mappings mutate. This
was rejected.

### Hardcoded signing and proof algorithms

Reverse-porting one boot script's constants into Python would break when the
server sends a different boot script. The implementation therefore executes
the downloaded VM through QuickJS.

### Treating protobuf as JSON

The typeahead and post endpoints return binary protobuf, not JSON. The
`content-type` header must be checked and the current VM decoder must be used.

### Re-validating every request

The frontend caches the session and validation window. Repeating the complete
flow for every request is unnecessary and increases latency and request
volume. The implementation reuses the session while it is valid.

### Ignoring the query string during signing

The browser signs the complete request path, including query parameters. For
example, the signed path is:

```text
/api/v1/typeahead?q=amsterdam
```

Signing only `/api/v1/typeahead` produces a different signature.

## Step 6: Implementation decisions

The final client uses:

- `httpx.AsyncClient` for asynchronous HTTPS requests.
- QuickJS to execute the current boot VM inside Python.
- A shared session state and an `asyncio.Lock` for initialization.
- The current boot VM for signing, proof-of-work, proof, and decoding.
- A 20-per-second lookup limiter.
- A 5-per-second search/page limiter.
- Proxy rotation and cooldown after transport failures, `401`/`403`, or `429`.
- Cursor-based pagination with duplicate-cursor protection.
- Organized JSON responses for places, hashtags, people, posts, authors, and
  metrics.

## Step 7: Rate limiting behavior

The rate limiter spaces requests rather than allowing an uncontrolled burst:

```text
Lookup:  1 request every 0.05 seconds = 20 requests/second
Search:  1 request every 0.20 seconds = 5 requests/second
```

The limits are process-wide because the limiter is owned by the shared
`ChirpBridge`. The recommended deployment uses one worker. A multi-worker
deployment would need a shared Redis or database limiter to enforce one global
rate across all workers.

## Step 8: Reliability findings

The following details were important for reliable replay:

- Keep the `x-seq` counter monotonic for a session.
- Re-authenticate after an expired session or `401`/`403` response.
- Refresh validation before its expiry safety window.
- Use the browser-style `Referer` containing the tester query parameter.
- Rotate a proxy after network failure or rate limiting.
- Avoid following hidden or unrelated application links such as the hidden
  `/api/v1/users/all` link found in `index.html`.
- Never commit the tester key or proxy credentials.

## Validation performed

Offline tests cover:

- Lookup categorization into places, hashtags, and people.
- Cursor pagination through multiple response pages.
- Duplicate-free post aggregation.

The implementation was also checked against captured protobuf responses and
captured boot behavior. Live requests should be run only with the current
tester key loaded from the environment.

## Reproduction instructions

From the repository root:

```powershell
$env:TESTER_KEY = "your-current-key"
python -m pip install -r requirements.txt
uvicorn app.main:app --host 127.0.0.1 --port 8000 --workers 1
```

Lookup:

```http
GET /v1/lookup?q=amsterdam
```

Search:

```http
POST /v1/search
Content-Type: application/json

{
  "place_id": 120,
  "max_pages": 10
}
```
