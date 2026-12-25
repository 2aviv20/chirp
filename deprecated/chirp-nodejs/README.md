# Chirp client for Node.js

A small client with the same division of work as the site's own
`web_files/app.js`. It has no dependencies and needs Node.js 24.5 or later.

**Lookups and searches work with the local mock server only.** With the live
service it can only ask for a session. See [What is missing](#what-is-missing).

## Use

Start the mock server from `chirp-mock-server` (needs Go):

```
go run ./cmd/mockserver -fixtures ../chirp-nodejs/testdata/mock
```

Set `TESTER_KEY` to any made-up value; the mock server does not check it, so
do not use a real key. Save this as `example.mjs` in this directory and run
`node example.mjs`:

```js
import { ChirpClient, loadConfig } from './src/client.js';

const client = new ChirpClient(loadConfig());
const [place] = await client.typeahead('exampleville');
let page = await client.search({ place_id: place.id });
console.log(page.total, page.items);
if (page.hasMore) page = await client.searchMore();
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `TESTER_KEY` | none, required | Sent in the `x-tester` header. Never logged, stored or put in an error or URL. |
| `CHIRP_BASE_URL` | `http://127.0.0.1:8081` | `http` on `127.0.0.1`, `[::1]` or `localhost`, or exactly `https://chirp.clerix.io`. |
| `CHIRP_PROXY_FILE` | `proxies.txt` here, if it exists | Proxies for the live service |

### Live check

With the real key in `TESTER_KEY`, this sends one session request to the live
service and prints the outcome, without the key or the token:

```
npm run check-live
```

It does not retry. Even if a session opens, the client stops there, because the
next step is the device check.

### Proxies

Put one `host:port:username:password` per line in `proxies.txt`. Git ignores this
file, so the credentials are not committed. Without it, connections are direct.
Requests to this computer never use a proxy.

- A session keeps one proxy. Each new session takes the next one in the list.
- If a connection fails, the next call opens a session through the next proxy. The
  failed request is not sent again.
- A 403 or 429 does not change the proxy, so the pool is not used to get around a
  refusal or a limit. A rate limit pauses the whole client.
- Each run starts at the first proxy.

## Structure

| File | Contents |
| --- | --- |
| `src/client.js` | `ChirpClient`: `raw`, `ensure`, `call`, `typeahead`, `search`, `searchMore` |
| `src/integration.js` | The three steps that the site's boot script performs, as an interface |
| `src/check-live.js` | The live check |
| `src/config.js` | Environment variables and address check |
| `src/transport.js` | Sends one request, directly or through a proxy |
| `src/errors.js` | `ChirpError`, with a `code` such as `http_error`, `rate_limited` or `timeout` |
| `testdata/mock` | Synthetic fixtures for the mock server |

## Compared with app.js

| Function | In `app.js` | Here |
| --- | --- | --- |
| `raw()` | Adds the key, session and signature headers and sends one request | The same, plus a timeout. Signature headers come from the integration. |
| `ensure()` | Opens a session, runs the boot script, solves the challenge and validates the device. Renews 20 s early and shares one attempt between callers. | The same session handling. Everything from the boot script on is the integration's `validate`. |
| `call()` | Calls `ensure()`, then `raw()`. On 401 it opens a new session and tries once more. Decodes JSON or Protobuf. | The same. Protobuf goes to the integration's `decode`. |
| `search()` | Sends the search, keeps the parameters and cursor, and draws the page | `search()` and `searchMore()` return data. Nothing is drawn. |

Differences made on purpose:

- `app.js` checks for few error statuses, so a 403 from a search is treated as a
  result. Here every status other than 2xx is an error.
- `app.js` keeps the old cursor if a new search fails. Here a new search always
  starts without one.
- After a 429, or when `ratelimit-remaining` is 0, nothing is sent until the
  limit resets.
- A 401 is the only response that leads to a second attempt. A 403 never does.
- The key is not read from the page address or kept in storage.

## Browser features missing in Node.js

| Used for | Browser feature | In Node.js |
| --- | --- | --- |
| Reading the key | `location`, `sessionStorage` | No `location`. Replaced by `TESTER_KEY`. |
| Requests | `fetch` with relative paths | Replaced by `node:https`, which supports proxies, and a base URL. |
| Search box and results | `document` | Missing, and not needed: the client returns data. |
| Boot script | `document`, `window`, `screen` | Missing. **Not replaced.** |
| Boot script | `navigator` | Exists, but describes Node.js and has few fields. |

The boot script rows come from a text search of the six captured scripts, which
were not run. Supplying made-up values would imitate a browser to pass the
device check, so this client does not.

## What is missing

Requests, session handling, JSON, errors, rate limits, lookup, search and paging
are implemented and tested locally. **There is no live integration.** Evaluated
on 24 December 2026, without contacting the service.

### Documented requirements for a live session

The exercise guide gives only these: use normal HTTPS requests to the site, send
the key as `x-tester` on every request, and note that the key works for 3 hours
from its first request. It says that there is no API documentation. It mentions
no required browser headers, device check or signature.

### Verified

- The captured browser flow is: session, boot script, challenge, signed
  validation, then signed lookups and searches.
- A signed request has `x-ts`, `x-seq`, `x-edge-key` and `x-sig`. The signing
  function, the edge key and the decoder all come from the boot script.
- All 39 captured lookup and search responses were Protobuf.
- The service refused two session requests from the Go client and one from this
  client with status 403 and `forbidden`. They met the documented requirements.
  All three were direct connections.
- The interface can carry the whole flow. A throwaway integration with made-up
  values made the same five requests in the same order as `app.js`, against a
  local server, with the key, session and signature where they belong.
- `TESTER_KEY` is read from the process environment unchanged. It is used only
  for the `x-tester` header and to keep it out of error messages.

### Assumed

- It refuses clients that do not look like a browser. The reason is not known.
- `app.js` also accepts JSON from lookups and searches, so the service may be able
  to send it. No capture shows this.
- The three search parameters here are the only ones seen. There may be others.

### Gaps in this client

| Gap | Effect on a live integration |
| --- | --- |
| No `validate`, `sign` or `decode` for the live service | Nothing after the session can work |
| If validation answers 401, the session is kept until it is due for renewal | `app.js` opens a new session at once, so `ensure()` would have to as well |
| `validate` gets only the token | It must be given the client to send its requests with `raw()` |
| Requests ask for `application/json` | The captured lookups and searches were Protobuf |
| One session at a time | Advertised limits apply to one address: 90 lookups and 10 searches a minute, against the required 20 and 5 a second. Using several proxies at once would need several sessions. |

These were left alone because nothing can use them yet.

### Options

1. **Supported access for programs.** The organiser says how a non-browser client
   opens a session, or offers access without the device check. This fits the
   design best: only an integration and the gaps above are needed.
2. **Permission to act as the page does.** The organiser states that running the
   boot script and supplying device details from a program is part of the exercise.
   The project's current rules forbid this, so they would have to change first.
3. **A real browser.** A program operates the original page in a real browser,
   which passes the check as itself. This also needs the organiser's approval,
   because the site may not want automated use. It would replace most of this
   client, and the limits stay the same.
4. **Local only.** Keep the client as it is, with the research as the result.

### About the local tests

The mock's session response copies the shape of a captured one, with made-up
values. The mock does not check sessions, so expiry, 401 and proxies are tested
against small servers inside the tests. The client names itself
`chirp-nodejs/1.0`.

## Test

```
npm test
```

The tests use only this computer and made-up values. Some start the real mock
server and need Go. If `go` is not on `PATH`, set `GO` to its full path;
otherwise those tests are reported as skipped.
