# Chirp API

A small JSON search API in Go, using only the standard library.

**Status:** all data comes from the local mock server. The optional `upstream`
provider can only check access to the live service. What is known about it is in
[RESEARCH.md](RESEARCH.md).

## Run

Needs Go 1.22 or later, and `chirp-mock-server` next to this directory.

Start the mock server from `chirp-mock-server`, using this project's fixtures:

```
go run ./cmd/mockserver -fixtures ../chirp-api/testdata/mock
```

Then start the API from this directory:

```
go run ./cmd/chirp-api
```

```
curl "http://127.0.0.1:8080/v1/places?q=example"
```

## Configuration

All settings are environment variables. The API checks them at startup and exits
with an error if one is invalid. Empty counts as unset.

| Variable | Default | Meaning |
| --- | --- | --- |
| `CHIRP_PORT` | `8080` | Port on 127.0.0.1; `0` picks a free one and logs it |
| `CHIRP_MOCK_URL` | `http://127.0.0.1:8081` | Mock server; only loopback hosts are accepted |
| `CHIRP_PROVIDER` | `mock` | `mock` or `upstream` |
| `TESTER_KEY` | unset | Tester key; required for `upstream` |
| `CHIRP_PROXY` | unset | Optional HTTP proxy for `upstream`, as `host:port:username:password` |

### Upstream provider

With `CHIRP_PROVIDER=upstream` the API opens one session at startup, which uses
the network and the key. It exits if that fails. Lookups and searches then answer
501 `not_supported` without sending anything; [RESEARCH.md](RESEARCH.md) explains
what is missing.

It identifies itself as `chirp-api/1.0` and accepts JSON. It contacts only `https://chirp.clerix.io`, follows no redirects and never
retries. When a response says that a limit is used up, or is a 429, it sends
nothing until the advertised reset.

Each request logs one line with the method, path, status, content type, duration,
rate-limit headers, and whether a key and a proxy are set. The body, cookies and
all other headers are never logged.

If an error response is JSON, the error also shows its `error`, `code` and
`message` fields. The service does not document its error format, so for any other
object only field names are shown. Text is cut to 200 characters, and anything
that could be a credential, URL or IP address is replaced by `[redacted]`. API
clients never see these details.

| Startup error | Meaning |
| --- | --- |
| `did not accept the tester key or session` | Status 401 |
| `blocked the request` | Status 403. The service was reached and refused. The response does not have to say why, and the API does not retry. |
| `rate limit was reached` | Status 429 |
| Anything else with `got no response` in the log | A network, TLS or proxy failure |

### Secrets

`TESTER_KEY` and `CHIRP_PROXY` must be ASCII without spaces or line breaks. The
mock provider ignores them. To set one for the current PowerShell window without
showing it or saving it in the command history:

```powershell
$env:TESTER_KEY = [Net.NetworkCredential]::new("", (Read-Host "Tester key" -AsSecureString)).Password
```

- The API never logs them. The startup line only shows whether each is set.
- In code they are `config.Secret` values, which print, log and encode as
  `[redacted]`. Call `Reveal` only where the value is sent.
- Never put a real secret in code, fixtures, tests, URLs or committed files.
  `.env` files are ignored by Git, and the API does not read them.

## Endpoints

These are this project's own API, not a description of any upstream.

| Request | Response |
| --- | --- |
| `GET /health` | `{"status":"ok"}` |
| `GET /v1/places?q=text` | `{"data":[{"id":1,"label":"Exampleville","count":12}]}` |
| `GET /v1/hashtags?q=text` | `{"data":[{"id":3,"label":"#example","count":34}]}` |
| `GET /v1/people?q=text` | `{"data":[{"id":4,"label":"@example_user","count":5}]}` |
| `GET /v1/search?place_id=1` | A page of posts at a place |
| `GET /v1/search?hashtag_id=3` | A page of posts with a hashtag |
| `GET /v1/search?q=text` | A page of posts matching text |

The mock matches `q` anywhere in a lookup label. The captured live lookups only
show prefix matches, so do not rely on matches inside a word.

In lookups, `count` is left out when the provider does not supply it, and one
leading `#` in `q` is ignored.

### Search

Use exactly one of `place_id`, `hashtag_id` and `q`. IDs come from the lookups.

```json
{
  "data": [
    {
      "id": 107,
      "text": "Quiet synthetic morning #example",
      "author": {"id": 5, "handle": "example_user"},
      "place": {"id": 1, "name": "Exampleville", "lat": 10.5, "lng": -20.25},
      "hashtags": ["example"],
      "created_at": "2026-01-01T00:00:00Z",
      "likes": 0,
      "replies": 0,
      "reposts": 1,
      "impressions": 10
    }
  ],
  "next_cursor": "...",
  "total": 5
}
```

For the next page, repeat the request with `cursor` set to `next_cursor`,
URL-encoded. `next_cursor` is left out on the last page. `place` and `reposts`
are left out when unknown.

### Errors

Errors look like `{"error":{"code":"...","message":"..."}}`:

| Status | Code | Cause |
| --- | --- | --- |
| 400 | `invalid_query` | Lookup: `q` is missing, blank or only `#`. Search: not exactly one filter, or an ID that is not an integer |
| 400 | `invalid_cursor` | The provider rejected the cursor |
| 404 | `not_found` | Unknown path |
| 405 | `method_not_allowed` | Method other than GET or HEAD |
| 501 | `not_supported` | The configured provider does not implement this |
| 502 | `provider_error` | The provider failed; the cause is only logged |
| 503 | `rate_limited` | The provider refused the request because of its rate limit |
| 504 | `provider_timeout` | The provider took longer than 10 seconds |

## Structure

```
cmd/chirp-api         startup, choice of provider
internal/config       environment variables and the Secret type
internal/httpapi      HTTP and JSON; calls lookup and search
internal/model        places, hashtags, people, posts and pages
internal/lookup       lookup logic and its Provider interface
internal/search       post search logic and its Provider interface
internal/mockhttp     both Providers, for the local mock server
internal/upstream     live client: key, proxy, session check, errors, rate limits
internal/integration  tests against the real mock server binary
testdata/mock         fixtures and filter rules for the mock server
```

`lookup` and `search` never import `net/http` or a provider, and tests enforce
that. To add a provider, implement the interface in its own package and select it
in `cmd/chirp-api/main.go`.

## Test

```
go vet ./...
go test ./...
```

The integration tests build and start `../chirp-mock-server` themselves on free
loopback ports. They are skipped if that directory is missing. To include the
race detector, run `go test -race ./...`; it needs cgo and a C compiler such as
gcc.

## Performance

```
go test -count=1 ./internal/integration -run TestThroughput -perf 30s -v
```

This starts the mock server and sends lookups and searches at the same time, at
their required rates. It checks the content of every response, and fails if any
is wrong or a rate is missed. Without `-perf` it is skipped.

Result on 24 December 2026 (Windows 11, Intel Core i5-12400F, Go 1.27.4):

| Workload | Target | Achieved | Successful | Failed | p50 | p95 | p99 |
|---|---|---|---|---|---|---|---|
| Lookup | 20/s | 20.00/s | 600 | 0 | 0.52 ms | 0.79 ms | 1.77 ms |
| Search | 5/s | 5.00/s | 150 | 0 | 0.52 ms | 0.72 ms | 1.45 ms |

Requests start on a fixed schedule, so a slow response cannot reduce the load.
Latency covers the whole path through the API and the mock server on localhost.
The Windows clock advances in steps of about 0.5 ms, so treat latencies as
approximate. They say nothing about the live service, which advertises much lower
limits; see F-006 in [RESEARCH.md](RESEARCH.md).
