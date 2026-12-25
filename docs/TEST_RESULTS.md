# Test Results

This file records validation results for the Chirp API challenge.

Secrets must not be recorded here. Replace tester keys, session tokens,
signatures, and proxy credentials with `<REDACTED>` before adding output.

## Latest offline verification

| Working files | Passed | Skipped | Failed |
|---|---:|---:|---:|
| Local project with both replay captures | 23 | 0 | 0 |
| Temporary copy of app and tests without HAR files or .env | 21 | 2 | 0 |

Both runs used the same installed dependencies and unittest discovery.
The second run checked file dependencies. A fresh install from a Git clone
remains unverified. The two skipped replays require the original Amsterdam
and New York captures. The five demo tests passed in both runs.

The latest handling tests distinguish an empty result from all-placeholder
records. The latter produce `502 upstream_placeholder_data` in the wrapper.
Historical HTTP 200 entries below describe the original observations.

## Historical results

| Date | Test | Result | Notes |
|---|---|---|---|
| Current session | Initial unit tests | PASS | 2 tests passed: lookup categorization and cursor pagination. |
| Current session | API startup | PASS | Uvicorn started on `127.0.0.1:8005` with one worker. |
| Current session | `GET /v1/lookup?q=amsterdam` | SHAPE ONLY | Request returned the expected `query` and `results` structure with places, hashtags, and people collections. |
| Current session | Full lookup field validation | FAIL | `GET /v1/lookup?q=amsterdam` returned `type: place`, but `id: 0`, empty `label`, and `count: 0`. The initial decoder hypothesis was superseded by inspection of the received bytes. |
| Current session | Lookup retest after restart | FAIL | The same default values were returned after rerunning the request. Restarting did not resolve the symptom. |
| Current session | `GET /v1/lookup?q=ams` | FAIL / diagnostic | The remote response was valid protobuf and decoded `type: place`, but the payload itself contained zero/empty values for ID, label, and count. This indicates a remote placeholder or client-state issue rather than a decoder exception. |
| Current session | Sequential lookup `a → am → ams` | FAIL / diagnostic | All three requests returned HTTP 200. Every response contained placeholder records with zero IDs and empty labels. Current run used `proxy=direct` and `proxies=0`. |
| Current session | `.env` proxy loading | PASS | `load_settings()` loaded 10 proxy entries from `.env`. |
| Current session | Proxy rotation to entry 2 | PASS / diagnostic | The log showed the second configured proxy. The response still contained zero/empty place fields. |
| Current session | Human-typing sequence `a → am → ... → amsterdam` | FAIL (functional) | All prefix requests received HTTP 200. However, every decoded item still had zero ID, empty label, and zero count. This sequence did not resolve the issue. |
| Current session | UI behavior comparison | FINDING | Frontend mouse selection sends `{ "place_id": <id> }`, while Enter sends `{ "q": "<text>" }`. The UI uses different payloads for place and free-text searches. |
| Current session | Post search with a known place ID, bypassing lookup | FAIL (functional) | HTTP 200, 316 bytes, five post records with zero IDs, blank text and null places. Reported total was zero. No usable posts were returned. Cause unknown. |
| 2026-12-25 | Unmodified headless Chrome 158 through Playwright | FAIL (refused) | Session creation returned 403 `{"error":"forbidden"}`. No lookup or search was sent. The same key worked in a normal browser about four minutes later. |
| 2026-12-25 | Local API on port 8006 (user console) | PASS for observed examples | Full-string New York lookup returned ID 140 and count 187. Place 140 and hashtag 42798 searches each returned 60 entries. Free-text search returned nonempty text. Atlantis returned 404 not_recorded with x-chirp-data=recorded. Source headers for successful responses were not captured. |
| 2026-12-25 | New York lookup on port 8006, source verified | PASS (recorded demo) | HTTP 200 with x-chirp-data: recorded. The full query returned New York, ID 140, count 187. This verifies the recorded lookup only. |
| 2026-12-25 | Live `new york` lookup with recorded browser device values | FAIL (functional) | Validation succeeded, then HTTP 200, 19 bytes, one blank place. The device values alone did not resolve the placeholder. |
| 2026-12-25 | Proxy connectivity (user-run curl) | PASS for tested proxy | The direct and proxied IP checks reported different egress addresses. The proxied address matched the selected proxy, and a proxied GET of the public Chirp homepage returned HTTP 200. Protected lookup and search endpoints were outside this check. |
| 2026-12-25 | New York live Python lookup | FAIL (functional) | Two runs returned blank place records with HTTP 200. The browser returned a populated suggestion for the same full query. |
| Offline | New York #4, Chromium and QuickJS | PASS | Both decoded the same suggestion and 20 posts. |
| Offline | New York #2, FastAPI replay | PASS | Six lookups and one page of 20 posts agreed with direct decoding. |
| User console | Recorded demo lookup for `sunri` | PASS (demo only) | User confirmed demo mode. Returned #sunrise, ID 42798, count 1910. |
| User console | Live lookup for `sunri` on port 8005 | FAIL (lookup), PASS (error handling) | Upstream HTTP 200, 21 Protobuf bytes, one hashtag with zero ID, empty label and zero count. Wrapper returned HTTP 502 upstream_placeholder_data. No usable ID for a follow-up search. |
| Offline | Hashtag search using the lookup ID | PASS (recorded) | Three pages returned 60 distinct posts, all tagged sunrise. The reported total matched 1910 and a next cursor remained. |
