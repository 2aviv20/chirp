# Chirp Protocol Reverse Engineering

## Overview

The HAR files didn't give me a magic decoder out of the box—they gave me
**just enough clues to connect the frontend code (`app.js`) to the
polymorphic `boot` VM**, and then verify the mechanics against the
captured payloads.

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

- `index.html` contained a hidden `/api/v1/users/all` honeypot link.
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


## Anti-Bot Protection Analysis

### Overview

Chirp appears to use a custom, polymorphic client-side attestation
and signing mechanism, combined with dynamic Protobuf schema
mutation, scoped rate limiting, and honeypot detection.

The observed mechanisms suggest a custom Anti-Bot implementation
rather than a conventional commercial Web Application Firewall
(WAF). However, the absence of an additional commercial WAF
has not been independently verified.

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

#### 7. Honeypot Detection

Static analysis of `index.html` identified a hidden link to
`/api/v1/users/all`.

The link appears to be a honeypot intended to identify automated
clients that indiscriminately discover and follow endpoints.

Its actual server-side behavior was not tested.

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
| Scoped Rate Limiting | Confirmed |
| Client Scoring | Header observed |
| Honeypot | Identified through static analysis |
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

Chirp implements a multi-layered Anti-Bot architecture combining
client identification, dynamic JavaScript, computational challenges,
device attestation, request integrity verification, protocol
obfuscation, and traffic management.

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
