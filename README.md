# Chirp Wrapper API

**Status.** The recorded demo works for the saved queries. Live Python
lookups and searches have returned blank records. The cause remains open.
See the [research report](research.md) for the investigation and
[test results](docs/TEST_RESULTS.md) for the evidence behind each finding.

## Quick start

Start at the repository root with your Python environment active. The checks
below used Python 3.10. Run subsequent commands from `chirp-python-api`.

```bash
cd chirp-python-api
python -m pip install -r requirements.txt
python -m uvicorn app.demo:app --host 127.0.0.1 --port 8006
```

Open [the recorded query list](http://127.0.0.1:8006/demo) or
[the interactive API docs](http://127.0.0.1:8006/docs).
The demo uses `app/demo_data.json` and runs without a tester key.

## Live environment variables
- `TESTER_KEY` (required): Tester token sent in `x-tester`.
- `CHIRP_PROXIES` (optional): Newline-separated `host:port:username:password` entries.
- `CHIRP_BASE_URL` (optional): Defaults to `https://chirp.clerix.io`.
- `CHIRP_DEBUG` (optional): Set to `1` for request and decoder diagnostics, including response content.
- `CHIRP_PROXY_STATE_FILE` (optional): File storing only the next proxy index.

## Live API

Set `TESTER_KEY` in the process environment or a local, ignored `.env`
file. Existing process variables take precedence. Keep debug logging off
when sharing logs.

```bash
python -m uvicorn app.main:app --host 127.0.0.1 --port 8000
```

## Recorded examples

The demo runs the same routes and response formatting on recorded browser
traffic. It uses no key, proxies or network access, and every response carries
the header `X-Chirp-Data: recorded`. Requests that were not recorded return 404
`not_recorded`; `GET /demo` lists what is available.

Example: look up `new york`, then search by the returned place ID.
```bash
curl "http://127.0.0.1:8006/v1/lookup?q=new%20york"
curl -X POST "http://127.0.0.1:8006/v1/search" -H "Content-Type: application/json" -d '{"place_id": 140}'
```
For a hashtag, look up `sunri` and search with `{"hashtag_id": 42798}`.
Each of these returns 60 posts from three recorded pages. For free text, search
with `{"q": "smooth early moment"}`, which returns the one recorded page. `next_cursor` is still set
because the live site had more pages than were recorded.

`tools/build_demo_data.py` rebuilds `app/demo_data.json` from local browser
captures. It drops all headers and refuses to write if a captured key, token or
signature would end up in the output.

## Errors
| Status | `error` | Meaning |
|---|---|---|
| 429 | `upstream_http_error` | Chirp still rate-limited the request after retries. |
| 502 | `upstream_http_error` | Chirp rejected or failed the request. |
| 502 | `upstream_transport_error` | Chirp or the proxy could not be reached. |
| 502 | `upstream_placeholder_data` | Chirp answered 200, but every record was blank. |

## Known limitation: live data
Against the live service, session setup and validation succeed, but lookups have
returned one blank record (`id: 0`, empty label) where the browser gets real
suggestions. The blank values are already in the raw response:
```text
q=new york  8a020f920205706c6163650800b201002000
q=new york  3a119a0205706c616365b00100820200f00100
```
The two responses came from different boots and different proxies. For the same
query, a browser received a populated New York record (ID 140, count 187). Offline replays preserved the tested records.
The client and network configurations differed between live runs, so the
cause remains unresolved.

Three recorded pages demonstrate cursor handling. Full pagination, coverage
of every filter and sustained rates of 20 lookups/s and 5 searches/s remain
unverified. The [research report](research.md)
discusses the limits advertised in the browser captures.

## Tests
```bash
python -m unittest discover -s tests -v
```
All tests run offline. With the current working files, 23 tests passed locally. A temporary copy
of `app/` and `tests/` with the same installed dependencies and no local
HAR files or `.env` produced 21 passes and two skips. The skipped tests
replay the original Amsterdam and New York HARs. The demo tests still run.
