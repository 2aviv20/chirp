# Chirp research notes

## Why I moved from Python and QuickJS to Node.js and Playwright

My first implementation used Python, FastAPI and QuickJS to execute the JavaScript supplied by the boot endpoint.

Although session initialization and validation appeared successful, the live Python client consistently received HTTP 200 responses containing placeholder records. Entity types were present, but IDs, labels and counts were empty or zero.

I investigated whether the problem originated in JavaScript execution or Protobuf decoding by running two offline experiments.

| Experiment | QuickJS | Chromium |
| --- | --- | --- |
| Boot script initialization | 20/20 successful | 20/20 successful |
| Exported object structure | 6 properties | 6 properties |
| Protobuf decoding | 34/34 successful | 34/34 successful |
| Decoded JSON comparison | Identical | Identical |

These results showed that both engines could initialize the tested boot script and decode the recorded responses consistently.

However, successful script initialization does not guarantee that every exported function behaves identically at runtime. QuickJS is a standalone JavaScript engine, while Chromium provides a complete browser environment, including APIs such as Canvas, WebGL, the DOM and Navigator.

This distinction motivated me to reconsider my architecture. I decided to build a second implementation using Node.js and Playwright, keeping browser-dependent JavaScript execution inside Chromium while managing application state, HTTP communication and Protobuf decoding separately in Node.js.

I also wanted to stay closer to the original `app.js` implementation and reduce the complexity introduced by translating behavior between Python and JavaScript.

**The decision to switch runtimes was based on a compatibility hypothesis.** I have not established that missing browser APIs caused the placeholder responses, and I have not yet verified the new Node.js implementation end to end against the live platform.

## How the standalone Node.js client works

I split the client between Node.js and a Chromium page controlled by Playwright. I use “VM” here to mean the JavaScript environment inside that page. The executable boot script stays in Chromium. Node.js manages requests and uses the schema from the boot script to decode the binary responses.

### Modules and responsibilities

| Module | Responsibility |
| --- | --- |
| [main.js](chirp-node-api/src/main.js) | Opens Chromium and a page, starts session setup and validation, and exports `lookup(q)` and `searchPosts(q)`. |
| [state.js](chirp-node-api/src/state.js) | Exports the shared `chirp` object for the current Node.js process. |
| [vm.js](chirp-node-api/src/vm.js) | Defines the browser-side validation function and extracts the Protobuf schema from the boot script. |
| [client.js](chirp-node-api/src/client.js) | Coordinates session creation, browser validation, signed HTTP requests and response handling. |
| [decode_proto.js](chirp-node-api/src/decode_proto.js) | Interprets the response bytes in Node.js using the supplied field mapping and timestamp offset. |

### Shared state

The client modules import the same object from [state.js](chirp-node-api/src/state.js). These are its initial values.

```javascript
export const chirp = {
  baseUrl: settings.baseUrl,
  testerKey: settings.testerKey,
  token: "",
  seq: 0,
  edge: null,
  headers: {},
  validUntil: 0,
  sessionExpiresAt: 0,
  schema: { PL: null, PT: 0 },
};
```

### Request lifecycle

1. **Session setup.** Importing `main.js` starts Chromium and runs initialization immediately. `createSession()` stores the session token, resets the sequence counter and records the session expiry. The client records `sessionExpiresAt` but does not use it to renew the session automatically.
2. **Evaluate the boot script in the browser VM.** I use Playwright’s `page.evaluate()` to run `validateSessionInBrowser()` inside Chromium. There, [vm.js](chirp-node-api/src/vm.js) fetches the JavaScript source from `/boot` and executes it with `eval()`. The resulting object and its functions stay in the page. After validation, Node.js stores the returned schema and validation expiry in the shared state.
3. **Sign each lookup or search before sending it.** Both operations use GET with a URL-encoded `q`. After checking `validUntil`, [client.js](chirp-node-api/src/client.js) uses an inline `page.evaluate()` callback to run the boot script’s signing function in Chromium. Node.js waits for the signature, adds it to the request headers and then calls `fetch()`. This path does not call the separate `signInVm()` export.
4. **Response handling.** The client decodes successful Protobuf responses in Node.js and parses other successful responses as JSON. An unsuccessful response recognized as an HTML error triggers one revalidation and retry. Other HTTP errors do not follow that retry path.

### Decoding outside the browser

The field numbers changed between my captures. I therefore kept the mapping with the client state instead of hardcoding field numbers in the decoder. This line in [client.js](chirp-node-api/src/client.js) stores the schema returned by browser validation.

```javascript
chirp.schema = result.schema ?? { PL: null, PT: 0 };
```

The lookup function selects the message type `TA`, while post search selects `Resp`. For a successful Protobuf response, the internal request helper passes that type, the response bytes and the current schema to the decoder.

```javascript
return { ok: true, data: decodeWithSchema(bytes, protoType, chirp.schema) };
```

The outer `signedRequest()` returns the decoded `data` to its caller. The `ok` flag belongs to the internal request helper.

### What the HTTP server runs

The standalone client and the Fastify server have separate entry points. [server.js](chirp-node-api/src/server.js) starts Fastify without supplying the client handlers, so valid requests to either route return HTTP 503. The [pagination helper](chirp-node-api/src/pagination.js) can collect pages from a handler that accepts a cursor. The standalone `searchPosts(q)` currently accepts only the query.

**I have not tested the new Node.js project end to end against live Chirp.** I consider it the more promising design. My tests did not establish that QuickJS caused the empty records, and I have not verified that switching to Playwright resolves them.

## How I investigated the application

```mermaid
flowchart TD
    A[Explore the feed and search UI] --> B[Record individual scenarios in DevTools]
    B --> C[Compare network requests with app.js]
    C --> D[Inspect Protobuf responses]
    D --> E[Revisit the boot script and field mappings]
    E --> F[Compare Chrome and Python results]
    F --> G[Reconsider the runtime design]
```

### Establishing a browser baseline

I opened the feed with the supplied tester key and checked which actions the interface offered. I explored search, looked for posting and liking controls, and checked how the interface loaded additional posts.

Amsterdam showed me why the exact UI action mattered. When I typed `amsterdam` and pressed Enter, I got no results in that test. When I clicked the Amsterdam suggestion, the page displayed posts. I had been treating those actions as equivalent. The input handlers in `app.js` showed that pressing Enter submits free text, while clicking a place selects an entity.

I also saw suggestions change as I typed. I tracked the intermediate queries separately from the final search.

```text
a → am → ams → amst → amste → amster → amsterd → amsterda → amsterdam
```

That observation raised a question I could check against the captures. Could a complete city name produce a valid suggestion on its own? The New York recording below showed that it could.

### Recording individual scenarios

I cleared the Chrome DevTools Network log between scenarios and saved separate HAR files. I compared the request order, paths, headers, bodies and responses. The initiator stacks helped me trace requests back to functions in `app.js`.

| Scenario | What I examined |
| --- | --- |
| Amsterdam, Berlin and Athens | Place suggestions and searches |
| New York, including two clicks on Load More | Full-query lookup, selection and pagination |
| Sunrise | Hashtag suggestions and search |
| Usernames | People suggestions and search behavior |
| Free text | How autocomplete and post matching differ |
| Repeated initialization | Changes in the JavaScript supplied at runtime |

I kept raw HAR files private because they contain session and authentication data. The examples below omit credentials and personal network addresses.

### Reading the frontend and the boot script

I compared `index.html`, `app.js` and the JavaScript returned by the boot endpoint. I wanted to understand where the client used the tester key, how it handled the challenge and which code processed the binary responses.

| Component | What I learned |
| --- | --- |
| `raw()` | Builds HTTP requests and attaches request metadata. |
| `ensure()` | Tracks initialization and validation lifetime. |
| `call()` | Coordinates requests and selects the response decoder. |
| `search()` | Keeps search parameters and the continuation cursor. |
| `render()` | Displays the returned posts. |
| Input handlers | Separate autocomplete, suggestion selection and free-text submission. |

The static files explained the UI flow. The boot response supplied JavaScript at runtime, including the information I needed to interpret the Protobuf fields.

### Session and validation lifetimes

In `chirp.clerix.io_main_search_user_name.har`, I observed two different lifetimes during initialization.

| Response | Recorded `ttlMs` | Duration |
| --- | ---: | ---: |
| Session | 1,200,000 | 20 minutes |
| Validation | 150,000 | 2 minutes 30 seconds |

The browser could still have a session when its validation window ended. The frontend tracked these lifetimes separately. It reused valid state across lookups and searches and checked validation with a 20-second margin. The capture also showed rate limits on initialization requests. These observations describe the captured run.

## My first Protobuf decoding attempt

The lookup and search responses had the content type `application/x-protobuf`. I first decoded the Base64 text in a HAR response and used Python's `blackboxprotobuf` to inspect the bytes without a predefined schema.

```python
import base64
import blackboxprotobuf

# encoded is the Base64 response body from one HAR entry.
data = base64.b64decode(encoded)
decoded, typedef = blackboxprotobuf.decode_message(data)

print(decoded)
print(typedef)
```

For one recording, I could print the suggestion type, ID, label and count with these field numbers.

```python
for item in decoded["23"]:
    print(
        item["38"].decode(),
        item["5"],
        item["9"].decode(),
        item["11"],
    )
```

I initially assumed those numbers would work across recordings. When the mappings changed, I went back to `app.js` to see how the frontend knew which fields to read. That led me to the schema supplied by the boot script. I used the matching mapping for each capture when comparing results. This is also why I separated the schema from the decoding code in the Node.js project.

## Evidence from the tests

### New York — was the complete query valid?

I checked a normal Chrome recording from December 25, 2026. If the complete city name were the problem, I would expect the browser lookup to fail too. Chrome returned New York, and clicking the suggestion produced 20 posts from a reported total of 187.

| Lookup for `new york` | Bytes | Type | ID | Label | Count |
| --- | ---: | --- | ---: | --- | ---: |
| Browser capture 4 | 27 | place | 140 | New York | 187 |
| Python run A | 18 | place | 0 | `""` | 0 |
| Python run B | 19 | place | 0 | `""` | 0 |

The HTTP details describe the upstream response. Each JSON example shows the first decoded suggestion with the surrounding `items` array omitted.

**Browser response (capture 4)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 27 bytes
```

```json
{
  "id": 140,
  "label": "New York",
  "type": "place",
  "count": 187
}
```

**Python response (run A)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 18 bytes
```

```json
{
  "id": 0,
  "label": "",
  "type": "place",
  "count": 0
}
```

**Python response (run B)**

```text
HTTP 200
Content-Type: application/x-protobuf
Size: 19 bytes
```

```json
{
  "id": 0,
  "label": "",
  "type": "place",
  "count": 0
}
```

The smaller response sizes drew my attention. The decisive evidence was the content of the Python responses. The category survived, but the bytes already encoded empty or zero values for the other fields. This ruled out the complete query being invalid in the browser. The browser and Python runs took place at different times and under different network conditions, so I could not isolate the cause.

### Free text — what did a genuine empty lookup look like?

I searched for `smooth early moment`. Autocomplete returned no suggestions. Pressing Enter still returned 20 posts from a reported total of 61, with a continuation value.

All 20 posts contained the three words. Only one contained the exact phrase. That page was consistent with matching the words in different orders. I checked only one query and one page, so I could not infer a general matching rule.

This gave me a useful comparison for New York. An empty suggestion list was a legitimate result for the free-text query. The Python response for New York contained a suggestion, but its fields were unusable.

### Proxy connectivity — could I reach the public site?

On December 25, 2026, I checked whether one supplied proxy was reachable. I compared my public IP address with and without the proxy, then requested Chirp's public homepage through it. I expected the second IP to match the proxy and the homepage to return HTTP 200.

I replaced the address and username with placeholders. curl prompted for the password interactively.

```powershell
curl.exe -sS https://api.ipify.org
curl.exe -sS -x "http://<PROXY_HOST>:<PORT>" -U "<USERNAME>" https://api.ipify.org
curl.exe -sS -o NUL -w "%{http_code}" -x "http://<PROXY_HOST>:<PORT>" -U "<USERNAME>" https://chirp.clerix.io/
```

| Check | Observed result |
| --- | --- |
| Direct public IP | Address A |
| Public IP through the proxy | Address B, different from A and matching the selected proxy |
| Public homepage through the proxy | HTTP 200 |

This confirmed connectivity through one proxy using curl. It did not verify the Python client's network path or the lookup and search endpoints.

