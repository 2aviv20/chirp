# Test Results

This file records validation results for the Chirp API challenge.

Secrets must not be recorded here. Replace tester keys, session tokens,
signatures, and proxy credentials with `<REDACTED>` before adding output.

## Results

| Date | Test | Result | Notes |
|---|---|---|---|
| Current session | Unit tests | PASS | 2 tests passed: lookup categorization and cursor pagination. |
| Current session | API startup | PASS | Uvicorn started on `127.0.0.1:8005` with one worker. |
| Current session | `GET /v1/lookup?q=amsterdam` | PASS | Request returned the expected `query` and `results` structure with places, hashtags, and people collections. |
| Current session | Full lookup field validation | FAIL | `GET /v1/lookup?q=amsterdam` returned `type: place`, but `id: 0`, empty `label`, and `count: 0`. The route works, but protobuf field decoding is incorrect for this response and must be investigated before submission. |
| Current session | Lookup retest after restart | FAIL | The same default values were returned after rerunning the request. The live boot/response pair must be inspected before testing search. |
| Current session | `GET /v1/lookup?q=ams` | FAIL / diagnostic | The remote response was valid protobuf and decoded `type: place`, but the payload itself contained zero/empty values for ID, label, and count. This indicates a remote placeholder or client-state issue rather than a decoder exception. |
| Current session | Sequential lookup `a → am → ams` | FAIL / diagnostic | Requests, signing, validation, and dynamic protobuf decoding all succeeded, but every response contained placeholder records with zero IDs and empty labels. Current run used `proxy=direct` and `proxies=0`. |
| Current session | `.env` proxy loading | PASS | `load_settings()` loaded 10 proxy entries from `.env`. |
| Current session | Proxy rotation to entry 2 | PASS / diagnostic | Persisted state selected the second proxy (`proxy=5.59.250.61`); session, boot, challenge, validation, signing, and protobuf decoding all succeeded. The response still contained zero/empty place fields. |
| Current session | Human-typing sequence `a → am → ... → amsterdam` | PASS / diagnostic | All prefix requests completed successfully on proxy 3 with valid signed protobuf responses, but every decoded item still had zero ID, empty label, and zero count. Typing cadence is not the cause of the placeholder data. |
| Current session | UI behavior comparison | FINDING | Frontend mouse selection sends `{ "place_id": <id> }`, while Enter sends `{ "q": "<text>" }`. The HAR confirms these are different search modes; place results require selecting/resolving the suggestion ID. |
