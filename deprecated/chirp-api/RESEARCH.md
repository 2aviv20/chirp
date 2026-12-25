# Research

What is known about the upstream, and how. Provider code may rely only on
**verified findings** in this file.

The findings below come from the captures in `../network_har` and the original
client in `../web_files`. The narrative notes are in `../research.md`.

**Current state: enough for the data models and for local lookup and search. The
live client is refused when it opens a session, and cannot look up or search.**

The captures contain live keys and session tokens. Do not publish or commit them.

## Rules

- A finding is verified when it has evidence that someone else can check.
- Anything else is an open question, however likely it seems.
- Never record credentials, tokens, cookies or personal data. Redact evidence.
- Fixtures stay synthetic. Reproduce the shape of a response, not real content.

## Verified findings

### F-001: One endpoint looks up places, hashtags and people

- Evidence: `GET /api/v1/typeahead?q=` in `app.js` and the captures. All 84
  captured items have an integer `id`, a `count` and two strings. In the 37 that
  could be decoded by name, those are `label` and a `type` of `place`, `hashtag`
  or `user`. People IDs are integers in all 15 cases.
- Limits: `app.js` treats `count` as optional. For the four places checked it
  equals the search `total`; hashtags and people were not checked. At most 8
  items were returned, and every match was a prefix match. The schema gives `id` a
  type code of its own, so a non-integer ID cannot be ruled out.
- Effect: `lookup.Provider` returns every kind from one call.

### F-002: Responses are Protocol Buffers whose field numbers change

- Evidence: the response schema is inside the script from `/api/v1/boot`. All 6
  captured scripts assign different field numbers to the lookup fields.
- Effect: a real provider cannot use fixed field numbers or a fixed `.proto`.
  The mock provider reads JSON instead.

### F-003: Post and page fields

- Evidence: the same schema, checked against 80 captured posts. A post has `id`,
  `text`, `author` (`id`, `handle`), `place` (`id`, `name`, `lat`, `lng`),
  `hashtags`, `created_at`, `likes`, `replies`, `reposts` and `impressions`. A
  page has `items`, `next_cursor` and `total`.
- Limits: `place` was always present, but `app.js` treats it, `reposts` and
  `total` as optional.
- Effect: `model.Post` and `model.Page`. Fields that look internal (`ab`, `rank`,
  `shard`, `trace`, `ui`, `experiment`, `link`, `request_id`, `took_ms`) are left
  out.

### F-004: `created_at` is encoded relative to a changing offset

- Evidence: the decoder adds a constant from the boot script. It differs in all
  6 captured scripts. The result is Unix time in seconds.
- Effect: none yet; needed when posts are decoded.

### F-005: Search takes one filter and pages by cursor

- Evidence: `POST /api/v1/search/posts` in `app.js` and the captures, with
  `place_id`, `hashtag_id` or `q`. Later pages repeat the filter and add `cursor`.
  Decoded pages with results held 20 posts, newest first, with `total` on each.
- Limits: combined filters were never sent. The response to a bad cursor and the
  last page of a longer result were not captured.
- Effect: `search.Query` requires exactly one filter, and cursors stay opaque.

### F-006: The advertised rate limits are far below the targets

- Evidence: `ratelimit-*` headers on the captured responses. Lookups advertise 90
  and searches 10, both with a reset of 60. Boot, challenge and validate requests
  lower the same counter as searches.
- Limits: no 429 was captured, so enforcement was not observed. How the lookup
  counter works is unclear.
- Effect: a 429 becomes `model.ErrRateLimited` and the API answers 503
  `rate_limited`. The targets of 20 lookups and 5 searches per second are only
  shown against the mock.

### F-007: The client must validate itself before it can search

- Evidence: `app.js` and the captures. The client opens a session, loads the boot
  script, solves a proof-of-work challenge, submits device details, and signs its
  requests. A session is issued for 20 minutes and a validation for 150 seconds.
- Effect: only opening a session is implemented, because that request is neither
  validated nor signed. See "Unsupported protocol features".

### F-008: The Go client's session request is refused

- Evidence: on 24 December 2026 at 14:08 the client's `POST /api/v1/session` got
  status 403 and a JSON body with the error `forbidden`, without a proxy. The
  response had no `ratelimit-*` headers, while both captured browser requests got
  201 with them.
- Ruled out: the key matches the captured one and is sent once, in `x-tester`.
  Method, path, HTTP version and empty body match the browser's request.
- Limits: the cause is not confirmed. What still differs is how the client
  identifies itself. Details are in `../research.md`.
- Effect: the client now names itself `chirp-api/1.0` and accepts JSON. The service
  refused that too, at 14:23. No further variations were tried.

### Template

```
### F-001: <one-sentence statement>

- Date:
- Source and method:
- Evidence (redacted):
- Limits (what this does not show):
- Effect on the code:
```

## Open questions

1. **Validation:** the exercise permits normal HTTPS requests and an API on top of
   the service. It does not say whether a client may invent the device details that
   validation asks for. Lookups and searches depend on the answer.
2. **Throughput:** the exercise supplies ten proxies, but the captured search limit
   is per IP and device. Is spreading requests over them how the targets are meant
   to be met?
3. **Lookup:** does `count` always equal the search total, is matching by prefix
   only, and is 8 the cap?
4. **Failures:** what do error responses contain? Only successes were captured.
5. **Paging:** how long is a cursor valid, how deep can it go, and what does the
   last page look like?
6. **Filters:** `app.js` sends `place_id`, `hashtag_id` or `q`. Can they be
   combined, and is there an author filter?

## Assumptions and project decisions

These are not evidence about the upstream and may change.

| Assumption or decision | Reason |
| --- | --- |
| Mock lookups match anywhere in the label, so `ville` finds `Exampleville` | Requested. Captures only show prefix matches, so the live service may not do this |
| IDs are always integers | True of every capture, but the schema does not guarantee it |
| A search has exactly one filter | `app.js` never combines them |
| Mock pages hold 2 posts | Keeps fixtures small |
| Mock cursors and `invalid_cursor` are the mock's own | The live behaviour is unknown |
| Mock posts carry `_hashtag_ids`, which are never sent | Posts only contain hashtag names, but searches use IDs |
| The mock serves JSON, not Protocol Buffers | The mock server only supports JSON |
| An unknown lookup type is an error | Makes a protocol change visible |
| Mock text search needs every word, in any order | Matches the observation in `../research.md` |
| Provider time limit of 10 seconds | Placeholder until real latency is known |

## Gaps between the mock provider and the live service

| Area | Mock provider | Live service |
| --- | --- | --- |
| Encoding | JSON | Protocol Buffers, field numbers from the boot script (F-002) |
| Timestamps | Unix seconds | Relative to a changing offset (F-004) |
| Access | None | Session, validation and signing (F-007) |
| Expired session | Not simulated | `app.js` opens a new session on a 401 |
| No matches | An empty `items` list | Lookups can have an empty body |
| Rate limits | Only if simulated | Advertised in headers (F-006) |

## Unsupported protocol features

`internal/upstream` implements both provider interfaces, but these parts are
missing, so its lookups and searches return `model.ErrUnsupported`:

| Feature | Why |
| --- | --- |
| Device validation | Needs browser details that a Go program could only invent |
| Proof-of-work and request signing | Only useful after validation, and their code changes with every boot script |
| Protocol Buffers decoding | Needs the schema from the boot script; without validation there is nothing to decode |
| Renewing sessions | Nothing uses a session yet |
| Several proxies | One is supported, so that requests are not spread to get around a limit |

Only the session request has been written for the live service, and the service
refuses it (F-008).

## Integration options

| Option | Result |
| --- | --- |
| Run the boot script in Goja | Checked with invented scripts only. Byte arrays, `DataView`, large numbers and stopping a runaway script all work. `document`, `navigator`, `screen`, `window` and `crypto` do not exist, so device validation could not run on real values. Not added as a dependency, since nothing would use it. |
| Drive a real browser | Device details would be real, but it is heavy, and throughput would still be limited. Not tried. |
| An official API or test access without device checks | The cleanest option, if the organiser offers one. |

Whichever is chosen, the change stays inside `internal/upstream`. The services,
models and HTTP layer already cover the known fields, cursors and errors.

## From findings to code

1. Record the finding here.
2. Add a synthetic fixture with the verified shape to `testdata/mock`.
3. Write the provider and its tests against the mock server.
4. Extend the models only if a finding calls for it.
