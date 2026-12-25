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
