# Chirp API

I built two clients to investigate how Chirp handles suggestions and post searches. The first uses Python, FastAPI and QuickJS. After the live Python client received blank records for queries that worked in Chrome, I built a second client using Node.js and Playwright to investigate browser compatibility. The [research report](research.md) covers the experiments and what remains unresolved.

**Start with the Python demo** to try lookup, search and pagination without a tester key. It uses recorded browser responses.

| Implementation | What you can run | Current status |
| --- | --- | --- |
| [Python demo](chirp-python-api/app/demo.py) | FastAPI on port 8006 | Replays saved queries and marks responses with `X-Chirp-Data: recorded`. |
| [Python live API](chirp-python-api/app/main.py) | FastAPI on port 8000 | Live requests have returned blank records. The wrapper reports these as HTTP 502. |
| [Node.js](chirp-node-api/README.md) | Fastify on port 8007 and offline tests | The browser client is separate. The default server returns HTTP 503 because it has no data handlers connected. |

## Quick start with recorded data

Use Python 3.10 in an active virtual environment. From the repository root, run the following in PowerShell.

```powershell
cd chirp-python-api
python -m pip install -r requirements.txt
python -m uvicorn app.demo:app --host 127.0.0.1 --port 8006
```

Open the [recorded query list](http://127.0.0.1:8006/demo) or [interactive API docs](http://127.0.0.1:8006/docs). The demo reads [demo_data.json](chirp-python-api/app/demo_data.json) locally. It makes no requests to Chirp.

### Look up New York and search by its ID

In a second PowerShell window, use the ID returned by the lookup.

```powershell
$api = "http://127.0.0.1:8006"
$lookup = Invoke-RestMethod "$api/v1/lookup?q=new%20york"
$place = $lookup.results.places[0]
$place | Format-List

$body = @{ place_id = $place.id } | ConvertTo-Json
$result = Invoke-RestMethod "$api/v1/search" -Method Post -ContentType "application/json" -Body $body
$result.pages_fetched
$result.posts.Count
$result.posts | Select-Object -First 3 id, text
```

The recording returns New York (ID 140), then 60 distinct posts across three pages. A remaining `next_cursor` means the browser recording ended while more results were available.

| Other recorded examples | Expected result |
| --- | --- |
| Look up `sunri`, then search with `{"hashtag_id":42798}` | 60 posts tagged `#sunrise` across three pages |
| Search with `{"q":"smooth early moment"}` | 20 posts from a reported total of 61, even though lookup returns no suggestions |

A recorded empty result returns HTTP 200. An unknown request returns HTTP 404 with `not_recorded`. Use `GET /demo` to see which inputs are available.

## Python API

Both Python modes expose the same two main routes.

- `GET /v1/lookup?q=...` returns the query and suggestions grouped by `places`, `hashtags` and `people`. Unrecognized categories appear under `other` when present.
- `POST /v1/search` accepts a JSON body and returns `posts`, `pages_fetched`, `next_cursor` and `meta`.

| Search field | Type | Purpose |
| --- | --- | --- |
| `place_id` | Integer | Search by a place ID from lookup. |
| `hashtag_id` | Integer | Search by a hashtag ID from lookup. |
| `q` | String | Submit a free-text search. |
| `filters` | Object | Merge additional search parameters into the request. Matching keys override top-level search fields. |
| `cursor` | String | Resume from a previously returned `next_cursor` with the same search parameters. |
| `max_pages` | Integer | Limit the number of pages per call. Defaults to 10 and accepts 1–200. |

### Live configuration

Set `TESTER_KEY` in the process environment or in a local, Git-ignored `chirp-python-api/.env` file. Existing environment variables take precedence. Keep credentials out of commits and shared logs.

| Variable | Purpose |
| --- | --- |
| `TESTER_KEY` | Required for the live Python API. |
| `CHIRP_BASE_URL` | Defaults to `https://chirp.clerix.io`. |
| `CHIRP_DEBUG` | Enables request and decoder diagnostics. Leave it off when sharing logs because it can include response content. |
| `CHIRP_PROXIES` | Optional proxy configuration. |
| `CHIRP_PROXY_STATE_FILE` | Optional location for the saved proxy index. |

After installing the Python dependencies, run this from `chirp-python-api`.

```powershell
python -m uvicorn app.main:app --host 127.0.0.1 --port 8000
```

| Python live response | Meaning |
| --- | --- |
| 429 `upstream_http_error` | The upstream rate limit persisted after retries. |
| 502 `upstream_http_error` | The upstream service rejected or failed the request. |
| 502 `upstream_transport_error` | The client could not reach the service or proxy. |
| 502 `upstream_placeholder_data` | The upstream response contained records, but every record was blank. |

## Node.js and Playwright

Use Node.js 22 or newer. From the repository root, run

```powershell
cd chirp-node-api
npm ci
npm start
```

Fastify listens on `http://127.0.0.1:8007`. Its routes are `GET /api/v1/typeahead?q=...` and `GET /api/v1/search/posts?q=...`. Both return `503 handler_unavailable` in the default configuration. Starting Fastify does not launch Chromium or load the Python recordings.

See the [Node.js README](chirp-node-api/README.md) for configuration, the HTTP contract and pagination behavior.

## Tests and limitations

Run the commands below from the repository root after installing both projects' dependencies.

```powershell
cd chirp-python-api
python -m unittest discover -s tests -v
cd ../chirp-node-api
npm test
```

| Suite | Local result | Coverage |
| --- | --- | --- |
| Python | 23 passed | Recorded demo, lookup, search, pagination, placeholder handling, transport and replay tests. Two replay tests skip when the private Amsterdam and New York HAR files are absent. |
| Node.js | 12 passed | Fastify with local handlers, configuration, pagination and decoding of 34 saved responses. |

These are offline checks. Complete live pagination, support for every filter and sustained throughput of 20 lookups and 5 searches per second remain unverified.

## Repository guide

| Path | Contents |
| --- | --- |
| [chirp-python-api/](chirp-python-api/) | FastAPI wrapper, recorded demo and Python tests |
| [chirp-node-api/](chirp-node-api/) | Fastify interface, standalone browser client, decoder and Node.js tests |
| [research.md](research.md) | Investigation, failed hypotheses and runtime comparisons |
| [docs/API_FLOW.md](docs/API_FLOW.md) | Observed browser request flow |
| [docs/APP_JS_ANALYSIS.md](docs/APP_JS_ANALYSIS.md) | Analysis of the original frontend |
