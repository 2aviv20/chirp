# Chirp Node API

This project contains a Fastify HTTP interface, a separate browser client and a Protobuf decoder.
**The default server has no data handlers connected.** Valid queries return HTTP 503
with `{"error":"handler_unavailable"}`. Starting Fastify does not launch Chromium,
create a session, contact Chirp or use saved results as a fallback.

See the [research report](../research.md) for the move from QuickJS to Playwright and the [repository README](../README.md) for the working Python demo.

## Local setup

Use Node.js 22 or newer. Run these commands from `chirp-node-api` in PowerShell.

```powershell
npm ci
npm test
npm start
```

Fastify listens on `127.0.0.1:8007`. Set `$env:PORT` before starting to select another port.
Press Ctrl+C to stop it. The package dependencies include Fastify and Playwright.
The HTTP server and tests do not require a browser installation or tester key.

## Environment settings

Node reads `.env` from the `chirp-node-api` directory at startup, independently of the working directory. Existing shell variables take priority. Restart after editing. If you have no local file, copy `.env.example` to `.env`. Keep credentials out of the example and version control.

| Setting | Behavior |
| --- | --- |
| `PORT` | Local Fastify port, default 8007 |
| `CHIRP_DEBUG` | Startup flag, enabled by 1, true, yes or on |
| `CHIRP_BASE_URL` | Initial client base URL with trailing slashes removed |
| `TESTER_KEY` | Optional client configuration value, separate from a session token |

Fastify does not require a key. Setting one does not connect the server to the browser client. This project does not implement proxy rotation.

## HTTP contract

Both routes accept a single GET query parameter, `q`.

| Route | Handler contract |
| --- | --- |
| `GET /api/v1/typeahead?q=amsterdam` | `lookup(q)` |
| `GET /api/v1/search/posts?q=new%20york` | `searchPosts(q)`, then `searchPosts(q, cursor)` for later pages |

Fastify URL-decodes a single string `q` and passes it through without trimming,
stripping prefixes or selecting a suggestion. Lookup returns one response unchanged.

For search, [pagination.js](src/pagination.js) follows each nonempty `next_cursor` in order.
Each request owns its results and cursors. The response retains first-page metadata,
combines `items`, reports the first available `total` (otherwise the number returned),
and includes `returned`, `pages` and `next_cursor: null`. A repeated cursor, invalid page
or failed request returns 502 instead of reporting a partial search as complete.

This operates on supplied page handlers. The separate browser client's current
single-argument search function does not consume a cursor. Live pagination is unverified.

To check the default server in a second PowerShell window, run

```powershell
curl.exe -i "http://127.0.0.1:8007/api/v1/typeahead?q=amsterdam"
curl.exe -i "http://127.0.0.1:8007/api/v1/search/posts?q=new%20york"
```

Both examples return 503 until handlers are available. Missing, repeated or extra query
parameters return 400. A handler exception or undefined result returns 502. A valid
empty items array is preserved.

## Source files

- [src/server.js](src/server.js) starts and stops the local HTTP server.
- [src/app.js](src/app.js) defines the two routes. [HTTP tests](tests/app.test.js) supply local handlers to verify the contract.
- [src/main.js](src/main.js) is the separate browser client. Importing it starts browser and network activity. The HTTP server and offline tests do not import it.
- [src/state.js](src/state.js), [src/vm.js](src/vm.js) and [src/client.js](src/client.js) belong to the existing client.
- [src/decode_proto.js](src/decode_proto.js) decodes binary responses using a supplied schema.

## Test scope

All 12 offline tests passed in the latest local run.

| Test file | Coverage |
| --- | --- |
| [app.test.js](tests/app.test.js) | Query validation, handler errors, empty results and the absence of a recording fallback |
| [config.test.js](tests/config.test.js) | Optional `.env` loading and shell variable precedence |
| [pagination.test.js](tests/pagination.test.js) | Independent concurrent searches, empty pages, repeated cursors and failed later pages |
| [provider.test.js](tests/provider.test.js) | Decoding 34 saved responses, checking Amsterdam fields and rejecting truncated input |
