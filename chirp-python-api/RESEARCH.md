# Chirp Protocol Reverse Engineering

## Overview

I traced the search UI in `app.js`, compared browser captures, and replayed
the responses through FastAPI. The recorded demo reproduces lookup and post
search for the saved examples. **Live integration remains incomplete.** In
the Python runs, the upstream response already contained blank records.
The cause is still unknown.

| Question | Evidence | Finding |
|---|---|---|
| Does the full city name work? | Browser lookup for `new york` | ID 140, label New York, count 187 |
| Does an ID alone resolve the live failure? | Python search using a known place ID | Five blank posts, reported total zero |
| Do the engines disagree on captured data? | QuickJS and Chromium on matched Amsterdam and New York fixtures | Equal decoded JSON on the tested inputs |
| Can the wrapper preserve a page? | Amsterdam and New York offline replay | All 20 IDs, texts, order and cursor matched per first page |
| How far did pagination run? | Recorded New York and sunrise examples | Three pages each. The final available page remains unverified |
| What remains unmeasured? | No live load test or exhaustive filter matrix | Sustained throughput and full filter coverage |

## Current blocker and how I tested it

I can reproduce the browser's results from a recording. I am still blocked on
getting usable lookup and post data from the live Python client after session
validation. I checked three points where the data could have gone missing.

1. **Lookup response bytes.** The normal browser's full `new york` query
   returned a 27-byte record with ID 140, label New York and count 187. In two
   Python runs, the same query returned HTTP 200 with 18- and 19-byte records.
   The records contained a place type, zero numeric values and an empty string
   before the wrapper formatted the response. A separate browser lookup with
   no suggestions returned a zero-byte body.
2. **Search request construction.** I supplied Amsterdam's known place ID to
   isolate search from lookup. An offline transport test verified that the
   first outgoing search body contained only `{"place_id":120}`. In the live
   known-ID test, the upstream response contained five post records with zero
   IDs and blank text. Obtaining a valid lookup ID was therefore only one
   part of the problem.
3. **Response processing.** I replayed the archived Amsterdam search response
   through the FastAPI route with the decoder from the same capture. All 20
   post IDs and texts, their order, and the next cursor matched direct
   decoding. QuickJS and Chromium also agreed on the archived responses in
   the offline comparison.

**What remains open.** The live browser and Python runs differed in client
configuration and network path. I could locate the discrepancy in the received
bytes, but could not establish its cause. The recorded demo identifies its
responses with `x-chirp-data: recorded`. Live throughput, exhaustive pagination
and complete filter coverage remain unverified. See [test results](TEST_RESULTS.md).

## Step 1: Spot the Anomalies in the HAR Headers and Bodies

First, I looked at what was *unusual* compared to a normal REST JSON API:

- **Custom request headers on every API call:** `x-tester`, `x-session`,
  `x-ts`, `x-seq`, `x-edge-key`, and `x-sig`.

- **Binary responses:** `content-type: application/x-protobuf` with
  base64-encoded bodies on `/api/v1/typeahead` and
  `/api/v1/search/posts`.

- **A JS payload coming from an API endpoint:** `GET /api/v1/boot`
  returned `application/javascript` (~6.5 KB) instead of JSON.

- **Two-tier rate-limit metadata + scoring:** `ratelimit-scope`
  (`ip` vs `ip-device`) and `x-edge-score`.

## Step 2: Anchor the Call Graph with `app.js` and Initiator Stacks

The HAR entries include `_initiator.stack` pointing straight into
`app.js` (`raw`, `ensure`, `call`, `search`).

Reading `app.js` alongside the HAR showed the application's control flow:

1. `POST /api/v1/session` establishes a session token (`x-session`).

2. `GET /api/v1/boot` returns an IIFE that is evaluated into `st.script`.

3. `GET /api/v1/challenge` returns `{ nonce, bits, ttlMs }`.

4. Client-side attestation is computed and submitted to
   `POST /api/v1/validate`.

5. Subsequent lookup and search requests use the application's
   request-signing mechanism.

## Step 3: Diff the Two `boot` Scripts to Prove Polymorphism

Comparing the `/api/v1/boot` response in the `10:45` HAR against the
`11:21` HAR was the key "aha" moment:

- Almost every internal identifier changed, including hash/HMAC
  helpers, pipeline arrays, and key-order arrays.

- Constants and XOR masks changed (`PK` / `PT`, `^ 72` vs `^ 172`).

- The Protobuf schema table `PL` shifted field numbers across boots.
  For example, `Resp`, `Post`, `Author`, `Place`, `TA`, and `Item`
  did not keep fixed tag numbers.

Because the interface exported by the IIFE stayed consistent even
while the internals mutated, hardcoding a Python reimplementation of
one capture's hashes or field IDs would break on the next boot.

## Step 4: Map the HAR Payloads to the VM Outputs

### Proof of Work and Validation

The captured validation responses contained:

    {"ok":true,"ttlMs":150000}

This indicated that attestation validity is cached rather than
requiring validation for every request.

### Protobuf Decoding

The boot VM contains a decoder that reads varints and length-delimited
fields using dynamically generated schema information.

The timestamp representation also changes between boots.

These findings explain why a static Protobuf schema would not be
sufficient.

### Traps and Edge Cases

- `index.html` contained a hidden link whose purpose remains unverified.
- Some search responses were short or empty, including the
  `classic_travel120` capture.
- `x-edge-key` rotation was observed during sessions.

## Step 5: Python Client and Wrapper

The implementation research identified several engineering requirements:

### Transport and Pacing

- Asynchronous HTTP communication using `httpx.AsyncClient`.
- Endpoint-specific throughput management.
- Respect for advertised rate limits and cooldown periods.
- Proxy configuration and connection management.

### JavaScript Runtime Compatibility

An embedded JavaScript runtime (`quickjs`) was investigated as an
alternative to executing JavaScript inside a browser.

### Remaining Compatibility Issues

- Browser-specific runtime dependencies.
- Session and attestation requirements.
- Dynamic request signing.
- Dynamic Protobuf schema compatibility.
- Timestamp normalization.
- Inconsistent `Item` field types, including `"a"`, during decoding.

## Conclusion

The research identified several layers of complexity beyond a standard
REST API:

- Session management
- Client validation
- Proof of Work
- Request signing
- Polymorphic JavaScript
- Dynamic Protobuf serialization
- Rate limiting

The primary technical challenge is compatibility with a protocol whose
implementation and binary schema change dynamically between sessions.


## Client checks and possible server-side explanations

### Overview

The browser code and captures show client-side validation, request signing,
changing Protobuf field numbers and quota headers. The server's enforcement
rules and the role of any commercial firewall remain unknown.

### Core Defense Layers

#### 1. Session Management and Ephemeral JavaScript VM

The application uses session-based communication and dynamically
loads JavaScript from the server.

The dynamically loaded VM provides functionality related to:

- Session validation
- Device identification
- Proof of Work
- Client attestation
- Request signing
- Response decoding

#### 2. Polymorphism and Runtime Mutation

Comparing multiple captured boot scripts revealed changes in:

- Internal function and variable identifiers.
- XOR masks and constants (`PK` and `PT`).
- Data transformation pipelines.
- Internal key-order arrays.
- Protobuf field mappings (`PL`).

Although the internal implementation changes, the VM's public
interface remains consistent.

This introduces additional complexity for static protocol analysis
and makes fixed implementations dependent on a particular boot version.

#### 3. Proof of Work and Device Fingerprinting

The application combines a SHA-256-based Proof of Work challenge
with browser and hardware fingerprinting.

Observed fingerprinting categories include:

- Canvas characteristics.
- WebGL renderer information.
- Installed fonts.
- Operating system and platform.
- Hardware concurrency.
- Device memory.
- Screen resolution and device pixel ratio.
- Timezone and language.
- Touch capabilities.

Successful client validation establishes a time-limited
attestation window.

#### 4. Request Signing and Sequencing

Protected API requests contain custom authentication,
session, timestamp, sequencing, and signature metadata.

The signing implementation is provided by the dynamically
loaded JavaScript VM.

This mechanism appears designed to enforce request integrity
and session consistency.

The exact server-side signature verification and replay
protection policies remain unverified.

#### 5. Dynamic Protobuf Schema

Lookup and search responses use the following content type:

`application/x-protobuf`

Unlike a conventional static Protobuf implementation, the
observed field mappings change between boot versions.

Affected message structures include:

- Lookup responses.
- Lookup items.
- Search responses.
- Posts.
- Authors.
- Places.

This introduces an additional protocol-obfuscation layer
and prevents relying on a single fixed message schema.

#### 6. Rate Limiting and Client Scoring

Captured responses expose several rate-limiting and
client-scoring headers:

- `ratelimit-limit`
- `ratelimit-remaining`
- `ratelimit-reset`
- `ratelimit-scope`
- `x-edge-score`

Two rate-limit scopes were observed:

- `ip`
- `ip-device`

The exact scoring algorithm and enforcement policies remain
unverified.

#### 7. Hidden link in the frontend

Static analysis of `index.html` identified a hidden link to
`/api/v1/users/all`.

I initially suspected a honeypot. Static inspection establishes only that
the link is hidden. Its purpose and server-side behavior remain unverified.

#### 8. Initial Client Identification

Standalone HTTP clients implemented in Go and Node.js received
HTTP 403 responses during session creation, while Chrome
successfully established sessions.

The following experiments did not resolve the rejection:

- Changing the implementation language.
- Changing the User-Agent.
- Adding an Accept header.
- Using a supplied proxy.
- Verifying the tester key and request format.

Potential additional identification mechanisms include:

- HTTP fingerprinting.
- TLS fingerprinting.
- HTTP/2 fingerprinting.
- Server-side client classification.

None of these additional mechanisms has been conclusively verified.

### Defense Layer Summary

| Defense Mechanism | Status |
|-------------------|--------|
| Session Management | Confirmed |
| Polymorphic JavaScript VM | Confirmed |
| Proof of Work | Confirmed |
| Device Fingerprinting | Confirmed |
| Request Signing | Confirmed |
| Request Sequencing | Observed |
| Dynamic Protobuf Schema | Confirmed |
| Scoped Rate Limiting | Quota headers observed, enforcement unmeasured |
| Client Scoring | Header observed |
| Hidden link | Observed, purpose unknown |
| HTTP Fingerprinting | Suspected |
| TLS Fingerprinting | Unverified |
| HTTP/2 Fingerprinting | Unverified |
| Commercial WAF | Unknown |

### Captured Research Evidence

- `network_har/chirp.clerix.io_main_search_new_york.har`
- `network_har/chirp.clerix.io_main_search_new_york_2_times_load_more.har`
- `web_files/app.js`
- `web_files/index.html`
- Additional captured boot scripts and API responses.

### Conclusion

The captures show dynamic JavaScript, client validation, signed requests and
rate-limit headers. Their role in the blank responses remains unknown.

The most distinctive characteristics are the polymorphic JavaScript
implementation and dynamically changing Protobuf schema.

The exact mechanism responsible for rejecting standalone HTTP clients
during session creation remains an open research question.

## UI behavior: Enter versus selecting a suggestion

The frontend has two different search paths. Selecting a place suggestion with
the mouse sends the resolved numeric ID:

```javascript
if (it.type === 'place') {
  search({ place_id: it.id });
}
```

Pressing Enter in the text box sends free text instead:

```javascript
$('q').addEventListener('keydown', (e) => {
  if (e.key === 'Enter') {
    search({ q: $('q').value.trim() });
  }
});
```

The captured `chirp.clerix.io_main_search_user_name.har` confirms the free-text
request shape:

```http
POST /api/v1/search/posts
Content-Type: application/json

{"q":"classic_travel120"}
```

These modes are not equivalent. The reliable place-search workflow is:

```text
typed text
    ↓
GET /api/v1/typeahead?q=ams
    ↓
select the place suggestion
    ↓
extract place_id
    ↓
POST /api/v1/search/posts {"place_id": <id>}
```

Typing `amsterdam` and pressing Enter uses `{ "q": "amsterdam" }`, which is a
free-text search and may return zero posts. A wrapper that accepts a city name
should resolve the typeahead suggestion first and then search by `place_id`.

## Follow-up: functional compatibility and placeholder responses

The live Python logs recorded boot and validation success messages, then HTTP
200 with Protobuf from typeahead. Those signals confirm that responses arrived,
while the fields establish whether the lookup supplied usable data. The client
passes the response bytes to the boot decoder and groups the returned items by
type in `lookup()`. The initial version passed through blank records. The current
wrapper reports an all-placeholder response as HTTP 502. The initial tests
stubbed the network and decoder together, so they covered grouping and
pagination only.

### 1. Check whether the empty values are already on the wire

- **Hypothesis.** Python normalization or the decoder removed populated values.
- **Experiment.** Inspect the sanitized 18-byte `ams` trace
  `8a010f5a05706c6163657800820100980100` and compare it with the logged
  decoded object and the archived Amsterdam capture.
- **Expected result.** A normalization loss would leave the label and nonzero
  values in the raw response.
- **Actual result.** The nested record contains the string `place`, two
  explicitly encoded zero varints and one zero-length value. Decoded output
  showed a blank label, zero ID and zero count. The archived Amsterdam capture
  contains a populated suggestion. The live logs also recorded the same
  placeholder outcome across the complete `a` to `amsterdam` sequence.
- **Conclusion.** Local normalization cannot recover values absent from these
  bytes. Adding intermediate prefixes did not resolve the symptom.
- **Remaining uncertainty.** The live decoder was not included in this trace.
  The reason Chirp supplied these values remains unknown.

### 2. Compare the lookup and post decoders in both engines

- **Hypothesis.** QuickJS and Chromium process the same Protobuf data differently.
- **Experiment.** Extract the schema, timestamp offset and decoder only from the
  Amsterdam HAR's matching boot response. Feed both engines identical bytes
  from the captured `ams` and place-search responses, plus zero-byte controls
  for `TA` and `Resp`. Playwright fulfilled the Chromium page at
  `http://localhost/` in memory and aborted other page requests. The full
  boot program and authentication code were outside the experiment.
- **Expected result.** A decoder incompatibility would show up as an exception
  or a difference in parsed JSON.
- **Actual result.** The engines produced equal parsed JSON for all four
  fixtures. The 27-byte lookup produced one populated Amsterdam suggestion,
  and the 4,564-byte search response produced 20 posts. Each empty control
  produced zero items. No decoder exception occurred.
- **Conclusion.** The captured decoder's binary response processing works in
  both engines for these inputs.
- **Remaining uncertainty.** This covered one archived boot and two nonempty
  payloads. It did not reproduce the live server's decision or establish
  compatibility with all boot versions or malformed responses.

### 3. Measure browser API availability and local decode cost

- **Hypothesis.** Browser APIs differ even when the decoder runs in both engines.
- **Experiment.** Probe API availability and canvas element creation with
  stock QuickJS and Playwright Chromium 158. Warm both engines and run
  500 in-engine decodes of the same search fixture. Sample each engine's
  heap after explicit garbage collection before and after the loop.
- **Expected result.** Chromium exposes DOM APIs. The typed-array decoder can
  run with the shared JavaScript primitives.
- **Actual result.** Both engines exposed `Uint8Array` and `DataView`.
  Chromium exposed DOM, navigator, screen, canvas, WebGL and font APIs.
  Creating a canvas element returned `CANVAS` in Chromium and raised
  `ReferenceError` in stock QuickJS. The 500 decodes produced 10,000 rows in
  both engines. Two spot runs measured QuickJS at 735–860 ms and Chromium at
  about 57–80 ms. QuickJS reported roughly 82 KB of used memory. Chromium
  reported about 1.43–1.62 MB of used JavaScript heap across the samples.
- **Conclusion.** Browser API availability differs and the measured decoder
  ran faster in Chromium on this fixture.
- **Remaining uncertainty.** The production client supplies limited browser
  mocks, whereas this probe used stock QuickJS. API presence does not verify
  rendering behavior or server policy. Heap counters use different accounting
  and exclude browser process overhead. These timings do not measure live
  throughput or startup cost.

### 4. Distinguish empty results from placeholder results

- **Hypothesis.** Valid no-match results and nonempty placeholder responses
  remain distinguishable at the Python response-handling layer.
- **Experiment.** Add offline tests using the sanitized decoded placeholder
  from the live trace, an empty lookup control, and a synthetic empty search
  with `total: 0` and no cursor.
- **Expected result.** Preserve genuine empty results and flag responses
  made entirely of blank records.
- **Actual result.** Earlier code returned blank records to the caller. Current
  offline tests verify that the wrapper rejects blank lookup and post records,
  maps the error to HTTP 502 (`upstream_placeholder_data`), preserves an empty
  result, and accepts an otherwise populated item with a zero count.
- **Conclusion.** A successful transport response can contain an unusable
  lookup record. An empty post list with zero total is a separate outcome.
- **Remaining uncertainty.** There is no verified server-side explanation for
  placeholder records and no blanket rule that a zero count alone is invalid.

### 5. Current-key browser baseline

- **Hypothesis.** The normal UI still returns a populated suggestion and posts
  when the user selects it under the current tester key.
- **Experiment.** Use the normal browser UI, type `ams`, select Amsterdam,
  and record suggestion visibility and the post outcome.
- **Expected result.** A populated suggestion followed by posts would show
  that the current account can obtain meaningful results through the UI.
- **Actual result.** The tester manually confirmed that the normal browser UI
  showed the Amsterdam suggestion and displayed posts after clicking it.
  This is a user-reported observation with the current tester key. The
  historical Amsterdam HAR independently records the same UI workflow.
- **Conclusion.** Meaningful lookup and search results are available in the
  normal browser UI. The earlier Python trace for the same query contained a
  placeholder record, so the two observed workflows produced different results.
- **Remaining uncertainty.** The runs were not a simultaneous controlled
  comparison. The server's reason for the difference remains unknown. Share
  the sanitized browser outcome and Python trace with the organizer and ask
  which backend integration they support.

### 6. Unmodified automated browser

- **Hypothesis.** A real browser engine that runs the site's own page obtains
  meaningful results without any device mocks.
- **Experiment.** On 2026-12-25 at 15:09 UTC, load the page once with Playwright
  and installed Chrome 158 in headless mode, on a direct connection. Nothing was
  disguised: the User-Agent said `HeadlessChrome` and `navigator.webdriver` was
  true. The plan was to type `new york` and select the suggestion.
- **Expected result.** A session, a populated suggestion and one page of posts.
- **Actual result.** `POST /api/v1/session` returned 403 `{"error":"forbidden"}`
  and `/api/v1/boot` returned 403. No lookup or search was sent. The page's
  repeated session requests were blocked locally, so only one reached the server.
- **Conclusion.** This run was refused before the device check. The body matches
  the refusal recorded for the Go client.
- **Follow-up.** A normal browser capture taken about four minutes later
  (15:12 UTC) with the same key returned lookups and posts with status 200, so
  key expiry does not explain the refusal.
- **Remaining uncertainty.** One run does not show which signal caused the
  refusal. No attempt was made to hide the automation.

### 7. Browser result for the complete query

- **Hypothesis.** The placeholder is specific to the complete string `new york`,
  which earlier captures did not contain.
- **Experiment.** Capture the normal browser UI on 2026-12-25 at 15:14 UTC,
  including the boot, and decode the responses with that boot's schema.
- **Expected result.** A placeholder here would point to the query itself.
- **Actual result.** `GET /api/v1/typeahead?q=new%20york` returned 27 bytes:
  `920118fa0105706c616365208c014a084e657720596f726b70bb01`. They decode to one
  place, New York, with ID 140 and count 187. Selecting it returned 20 posts
  from a reported total of 187.
- **Conclusion.** The query is valid and has a real answer. The Python client's
  18-byte and 19-byte responses to it held the same fields with blank values.
- **Remaining uncertainty.** The reason the server answers the clients
  differently is still inferred, not confirmed.

### 8. Advertised limits compared with the throughput targets

A browser capture at 15:12 UTC contained these rate-limit headers:

| Operation | Advertised limit | Scope | Target per minute | Estimated requests/min if 10 quotas are independent |
|---|---|---|---|---|
| Lookup | 90 per 60 s | `ip` | 1,200 | 900 |
| Search | 10 per 60 s | `ip-device` | 300 | 100 |

These estimates assume ten independent quotas and one upstream request per
operation. A paginated search can consume several requests. The headers
showed a reset value of 60. Neither the enforcement window nor independence
of quotas was measured. No live load test was run.

### 9. Free-text matching

- **Experiment.** Decode a browser capture from 2026-12-25 at 15:18 UTC in which
  `smooth early moment` was typed and submitted with Enter.
- **Actual result.** The lookup returned a zero-byte body, meaning no suggestions.
  `POST /api/v1/search/posts` with `{"q":"smooth early moment"}` returned 20 posts
  from a reported total of 61, with a next cursor. All 20 contain all three words,
  but only one contains the exact phrase.
- **Conclusion.** On this page, free text matched posts containing every word, in
  any order. A genuine no-match lookup is an empty message, unlike the placeholder,
  which is a record with blank fields.
- **Remaining uncertainty.** One query and one page were examined.

### 10. Device values from the tester's browser

Run after the tester reported the organiser's approval for this specific test.

- **Hypothesis.** The mocked device values cause the placeholder records.
- **Offline comparison.** The browser sent identical device values in all 13
  captures that include validation. The wrapper already matched seven of the
  twelve fields. `tz`, `lang`, `canvas`, `webgl` and `fonts` differed. With the
  recorded values, QuickJS produced the same proof as the browser in all three
  captures checked.
- **Experiment.** On 2026-12-25 at 15:32 UTC, send one live `new york` lookup from
  the Python client with the recorded values, through the supplied proxy pool.
  The option is `CHIRP_DEVICE_FILE`, and it is off by default.
- **Expected result.** A populated New York record if the device values were the
  only cause.
- **Actual result.** Validation succeeded, but the 19-byte response
  `9a0110ea0105706c61636570008a0200980200` again held one blank place.
- **Conclusion.** In this run, replacing the device values was not sufficient.
- **Remaining uncertainty.** One lookup was sent. The device values may still be
  one of several signals. The network address and other client differences remain
  untested.

### 11. New York replay and independent runtime check

- **Hypothesis.** The response might lose fields during decoding or conversion
  to the wrapper's JSON format.
- **Experiment.** For New York capture #2, replay the six recorded lookups
  in order (`n`, `ne`, `new`, `new`, `new y`, `new yo`) and the first search
  through FastAPI. Separately, compare QuickJS and Playwright Chromium with
  identical captured bytes and the matching decoder from New York #4.
- **Expected result.** Lookup items and post data agree with direct decoding.
- **Actual result.** All six lookups included ID 140. The wrapper preserved
  the first page's 20 post IDs, texts, order and cursor. In #4, both engines
  returned New York, ID 140, count 187 from 27 bytes and identical decoded
  JSON for the 4,757-byte response containing 20 posts.
- **Conclusion.** The wrapper preserved the tested browser data. The live
  Python traces contained different bytes before decoding.
- **Remaining uncertainty.** Offline replay cannot identify why the upstream
  responses differed. The separate one-run headless 403 occurred at session
  creation. Its relationship to the blank records is unknown.
