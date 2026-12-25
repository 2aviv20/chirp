## Research Progress

### 1. Environment Setup

- Set up Chrome DevTools and Burp Suite for HTTP traffic inspection.
- Selected Go as the primary implementation language.
- Created a local mock server for development and testing independently of the live environment.

### 2. Initial Network Analysis

- Recorded network traffic using Chrome DevTools and exported HAR files.
- Investigated the application's behavior with and without the tester key.
- Observed successful HTTP responses containing binary data rather than JSON.
- Identified Base64 encoding in the captured response data.
- Converted the encoded data into hexadecimal representation and identified readable strings within the binary payload.

### 3. Client-Side Static Analysis

Collected and reviewed the following client-side files:

- `index.html`
- `app.js`


Identified `app.js` as the main application script. The remaining JavaScript files were identified as Wappalyzer browser extension scripts and excluded from further analysis.

### 4. Key Findings

Static analysis of the application revealed several mechanisms:

- Session management
- Dynamically loaded JavaScript
- Proof of Work (PoW)
- Device validation
- Request signing
- Protocol Buffers serialization
- Rate limiting
- Cursor-based pagination

The use of Protocol Buffers was confirmed by the client-side response handling logic.

### 5. Dead Ends and Observations

- Initial attempts to access the application resulted in a blank interface despite successful HTTP responses.
- No JavaScript errors were reported in the browser console.
- Standard JSON inspection was insufficient because the application uses binary responses.
- Wappalyzer scripts were unrelated to the application logic.

### Current Status

#### Research

- [x] Development environment setup
- [x] Local mock server
- [x] Initial HTTP traffic capture
- [x] Binary response identification
- [x] Initial JavaScript static analysis
- [x] Protocol Buffers identification
- [x] Place lookup verification
- [x] Place search verification
- [x] Hashtag lookup verification
- [x] Hashtag search verification
- [x] People lookup verification
- [x] Free-text search verification
- [x] Cursor-based pagination verification
- [x] Username search investigation — zero results
- [ ] Author ID filtering verification
- [ ] Complete response schema verification
- [ ] Additional search filter verification
- [ ] Maximum pagination depth verification

#### Implementation

Completed items work against the local mock server only.

- [x] Go data models
- [x] Provider interface
- [x] Lookup service
- [x] Search service
- [x] Pagination implementation
- [x] Consistent JSON responses
- [x] Error handling
- [x] Unit tests
- [x] Integration tests
- [x] Performance and throughput testing

### Pagination Analysis

- Confirmed cursor-based pagination through browser network inspection.
- The initial search request contains the selected search filter.
- Subsequent requests include an additional cursor parameter.
- The client maintains pagination state using the `next_cursor` response field.
- The cursor appears to be Base64-encoded.
- Cursor validity, expiration, and maximum pagination depth remain unverified.
- Every decoded page that had results held 20 posts, newest first.
- `total` is present on every decoded page and stays the same between pages.
- `next_cursor` is absent when a search has no results. The last page of a longer result was not captured.
- Each Load More request repeats the original filter and adds the cursor.

Further inspection confirmed that the pagination cursor contains a Base64-encoded JSON object with four fields: `q`, `o`, `s`, and `t`.

In three captured Load More requests, `o` was 20 for the second page and 40 for the third, which is consistent with a result offset. The meaning of `q`, `s`, and `t` is unknown.

The exact semantics and validation requirements of these fields remain unverified. The application will treat pagination cursors as opaque strings, preserving their original representation.

### People Lookup and Search

- Successfully identified an existing user through the autocomplete functionality.
- Confirmed that the user had published a post containing the `#sunrise` hashtag.
- Selecting the user returned no search results.
- Static analysis revealed that selecting a user triggers a text-based search rather than an explicit author-ID filter.
- Author-based filtering remains unverified.

### Free Text Search Analysis

Tested the search query `smooth early moment` and received 20 posts.

All returned posts contained the three search terms, regardless of their order or position within the text.

The observed behavior suggests:

- AND-based keyword matching.
- Order-independent matching.
- No exact phrase requirement.
- Reverse chronological result ordering.
- An observed page size of 20 posts.

These findings are based on the observed test results and have not been exhaustively verified.

### Username Search Analysis

Tested searching for usernames belonging to authors of existing posts.

**Observations:**

- People lookup successfully returns matching users through autocomplete.
- Selecting a user from the autocomplete suggestions returned zero posts.
- Searching directly for a known username also returned zero posts.
- The frontend treats user selection as a free-text search rather than an explicit author ID filter.

**Conclusion:**

People lookup is verified. However, searching posts by username was unsuccessful.

Author ID filtering remains unverified. The observed behavior does not establish whether the backend supports this functionality.

**Captured evidence:**

- `network_har/chirp.clerix.io_main_search_user_name.har`

**Status:**

- People Lookup: Verified
- Username Search: Tested — zero results
- Author ID Search: Unverified


### Place Lookup and Search

Investigated place lookup and search using the application's autocomplete functionality.

Tested multiple locations, including:

- Athens
- Amsterdam
- New York
- Berlin
- Istanbul

Successfully retrieved matching places through autocomplete and displayed posts associated with selected locations.

Pagination was also tested using location-based searches.

In the captures for Athens, Amsterdam, Berlin and New York, the `count` shown for the place in autocomplete equals the `total` returned by its search. This was not checked for hashtags or people.

**Status:** Verified through browser interaction.

### Hashtag Lookup and Search

Tested hashtag lookup using `#sunrise`.

The autocomplete functionality successfully identified the hashtag, and selecting it returned associated posts.

**Status:** Verified through browser interaction.

### Response Schema Analysis

Obtained by reading the decoder in the captured `/api/v1/boot` scripts and decoding captured responses offline.

- The boot script contains the Protocol Buffers schema, including all field names.
- Field numbers and the `created_at` time offset differ in all 6 captured boot scripts. A fixed `.proto` file would therefore not work.
- Autocomplete items have `id`, `label`, `type` and `count`. The types are `place`, `hashtag` and `user`.
- Search responses have `items`, `next_cursor` and `total`, plus fields that look internal (`took_ms`, `request_id`, `experiment`, `link`).
- Posts have `id`, `text`, `author` (`id`, `handle`), `place` (`id`, `name`, `lat`, `lng`), `hashtags`, `created_at`, `likes`, `replies`, `reposts` and `impressions`, plus fields that look internal (`ab`, `rank`, `shard`, `trace`, `ui`).
- Post `hashtags` are names without the leading `#`, while autocomplete labels include it.
- Autocomplete IDs are integers for every type, including people. This held for all 84 captured items, 15 of them people. The schema gives `id` a type code of its own (`a`) rather than the integer code (`i`), so another type cannot be ruled out.
- Autocomplete returned at most 8 items. Every decoded match was a prefix match, ignoring the leading `#` or `@`.
- The local mock server differs on purpose: it matches anywhere in the label. For example, `ville` finds `Exampleville` in the mock, but no captured live lookup shows a match like that. Results that depend on it must not be expected from the live service.

**Limits:** Only captures that include their own boot script, or share one, could be decoded. The `#sunrise` and free-text captures could not.

### Integration Status

The exercise guide permits normal HTTPS requests to the service and use of the supplied proxies. The key works for 3 hours from its first request.

- The Go client requests a session with the tester key, handles HTTP errors and stops when an advertised limit is used up. This works against local servers.
- The live service refuses that request; see Session Failure Investigation.
- Live lookups and searches are not supported. They require passing the device check and signing requests.
- Goja, a JavaScript engine for Go, was tested with invented scripts. The language features work, but it has no browser objects, so the device check would need invented device details. This was treated as a dead end.

### Session Failure Investigation

The Go client's `POST /api/v1/session` is refused, while the browser's succeeds. The comparison was made offline, from the captures and a local test server.

**Confirmed:**

- The service answered the Go client with status 403 and `{"error":"forbidden"}`, without rate-limit headers and without a proxy.
- Both captured browser requests got status 201 with rate-limit headers.
- The key in the terminal has 24 characters and matches the captured key.
- The client reads `TESTER_KEY` unchanged and sends it once, in the `x-tester` header, as the exercise requires. A strict local server confirmed this with dummy keys.
- Method, path, HTTP version, empty body and `Content-Length: 0` match the browser's request. Neither sends cookies.
- One captured session request was the first in its capture, and the page response sets no cookie, so there is no sign of a required earlier step.
- The refused request identified itself as `Go-http-client/1.1`. It did not send `Accept`, `Accept-Language`, `Origin`, `Referer`, `Sec-Fetch-*` or `sec-ch-ua*`, which the browser does.
- Naming the client `chirp-api/1.0` with `Accept: application/json` made no difference: status 403, `forbidden`, no rate-limit headers.
- Both refusals took about 1.1 seconds (1.096 and 1.095).
- The Node.js client, named `chirp-nodejs/1.0`, was refused in the same way on 24 December 2026, in 0.47 seconds.

**Assumptions, not confirmed:**

- The service refuses the client because of how it identifies itself. This is the most likely cause, since the other parts of the request match. It could be a missing header, the `User-Agent`, or the TLS connection, which the captures do not show.
- Go's default `User-Agent` was not the only reason, since replacing it did not help.
- The address is probably not the reason, if the browser captures came from the same connection.
- The refusal happens before rate limits are counted, because the headers are missing.

**Open question for the organiser:** may non-browser clients open a session, and which headers must they send?

No browser headers were copied, because that would disguise the client to get past a block. The client now names itself `chirp-api/1.0` and sends `Accept: application/json`. This was tried once on the live service, at 14:23 on 24 December 2026, and was refused in the same way.

### UI Limitations

The visible application interface provides:

- Autocomplete for places, hashtags, and people.
- Place-based search.
- Hashtag-based search.
- Free-text search.
- Pagination through the Load More button.

No explicit author ID filter or additional search filter controls were identified in the visible interface.

Post interaction indicators, including likes, replies, and reposts, appear to be display-only elements.

### Performance Requirements

The exercise specifies the following throughput requirements:

- Lookup: 20 requests per second.
- Search: 5 requests per second.

Both were met locally on 24 December 2026, with the two workloads running at the same time for 30 seconds against the mock server and synthetic fixtures:

| Workload | Target | Achieved | Successful | Failed | p50 | p95 | p99 |
|---|---|---|---|---|---|---|---|
| Lookup | 20/s | 20.00/s | 600 | 0 | 0.52 ms | 0.79 ms | 1.77 ms |
| Search | 5/s | 5.00/s | 150 | 0 | 0.52 ms | 0.72 ms | 1.45 ms |

Every response was checked for valid JSON and the expected results. The clock on the test machine advances in steps of about 0.5 ms, so the latencies are approximate.

These figures cover only the Go API and the mock server. They say nothing about the live service, whose latency and rate limits have not been tested.

### Rate Limit Analysis

Read from the `ratelimit-*` headers in the captured responses.

| Requests | Advertised limit | Scope | Reset |
|---|---|---|---|
| Autocomplete | 90 | `ip` | 60 |
| Post search | 10 | `ip-device` | 60 |
| Boot, challenge and validate | 10 | `ip-device` or `client` | 60 |

- The post search counter dropped by one per request. Boot, challenge and validate requests lowered the same counter.
- The autocomplete counter did not drop on every request, so how it counts is unclear.
- Counters had recovered in captures taken more than a minute apart, which fits a reset of 60 seconds.
- No 429 response was captured, so enforcement was not observed. `app.js` does handle 429.
- The exercise targets equal 1,200 lookups and 300 searches per minute, about 13 and 30 times the advertised limits. The exercise supplies a pool of ten proxies. Even all ten and a direct connection, each within its advertised limit, would allow about 16.5 lookups and 1.8 searches per second.

Verified findings, assumptions and open questions are listed separately in `chirp-api/RESEARCH.md`.

### Captured Research Evidence

All captured HAR files are stored in the `network_har/` directory.

| Capture | Research purpose |
|---|---|
| `chirp.clerix.io_main_page_no_api_ky.har` | Initial access without tester key |
| `chirp.clerix.io_main_page_with_api_ky.har` | Initial access with tester key |
| `chirp.clerix.io_main_search_athen.har` | Athens search |
| `chirp.clerix.io_main_search_athen_load_more.har` | Athens pagination |
| `chirp.clerix.io_main_search_amsterdam.har` | Amsterdam search |
| `chirp.clerix.io_main_search_new_york.har` | New York search |
| `chirp.clerix.io_main_search_new_york_2_times_load_more.har` | Repeated pagination |
| `chirp.clerix.io_main_search_b.har` | Partial search input |
| `chirp.clerix.io_main_search_berlin.har` | Berlin search |
| `chirp.clerix.io_main_search_#sunrise.har` | Hashtag search |
| `chirp.clerix.io_main_search_#sunrise_search_username_posted_surise.har` | User lookup and search |
| `chirp.clerix.io_main_search_free_text_seach_smooth early moment.har` | Free-text search |
| `chirp.clerix.io_main_search_user_name.har` | Username search |

Capture descriptions are based on filenames and recorded browser observations.