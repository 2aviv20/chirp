# Chirp

A Go REST API for looking up places, hashtags and people, and for searching
posts. It uses only the standard library.

**Lookups and searches work against a local mock server with made-up data. They do
not work against the live service:** when last tried, it refused the live
client's first request with status 403. See [Limitations](#limitations).

| Path | Contents |
| --- | --- |
| [chirp-api](chirp-api/README.md) | The API: endpoints, configuration, structure, performance |
| [chirp-mock-server](chirp-mock-server/README.md) | The mock server: fixtures, filters, simulated failures |
| [research.md](research.md) | Research log |
| [chirp-api/RESEARCH.md](chirp-api/RESEARCH.md) | Verified findings, assumptions and open questions |

Captured traffic (`network_har/`) contains live keys, so Git ignores it and it is
not part of the submission.

## Run

Needs Go 1.22 or later. No key and no other setup is required. In one terminal:

```
cd chirp-mock-server
go run ./cmd/mockserver -fixtures ../chirp-api/testdata/mock
```

In a second terminal:

```
cd chirp-api
go run ./cmd/chirp-api
```

If port 8081 or 8080 is taken, start the mock with `-port`, and set
`CHIRP_MOCK_URL` and `CHIRP_PORT` for the API. An API answer of `provider_error`
usually means that the mock is not running or was started without `-fixtures`.

Then try:

```
curl "http://127.0.0.1:8080/v1/places?q=exam"
curl "http://127.0.0.1:8080/v1/hashtags?q=exam"
curl "http://127.0.0.1:8080/v1/people?q=user"
curl "http://127.0.0.1:8080/v1/search?place_id=1"
curl "http://127.0.0.1:8080/v1/search?q=quiet+morning"
```

## Live service

Set `TESTER_KEY`, and optionally `CHIRP_PROXY`, as described in the
[API README](chirp-api/README.md#secrets). Set `CHIRP_PROVIDER` to `upstream`,
then start the API as above; the mock server is not needed.

It opens one session at startup and stops with an error if it is refused, which
was the case when last tried. After that, lookups and searches answer 501
`not_supported`.

The key works for 3 hours from its first request.

## Test

Run in both `chirp-api` and `chirp-mock-server`:

```
go vet ./...
go test ./...
```

The integration tests in `chirp-api` build and start the mock server themselves.
The 30-second performance test is separate; see the
[API README](chirp-api/README.md#performance).

## Coverage

| Capability | Local API | Seen on the live service |
| --- | --- | --- |
| Look up places, hashtags, people | Yes, with the mock | Yes |
| Integer IDs for all three | Yes | Yes, in every capture |
| Search posts by place or hashtag ID | Yes, with the mock | Yes |
| Search posts by text | Yes, with the mock | Yes |
| Search posts by author | No | No such filter found; usernames returned no posts |
| Combine filters | Rejected with 400 | Never captured |
| Cursor paging | Yes, with the mock | Yes, up to the third page |
| 20 lookups/s and 5 searches/s | Yes, against the mock | Not tested; far above the advertised limits |

## Limitations

- **No live lookups or searches.** The service accepts them only from a client that
  has passed a proof-of-work and device check and signs its requests. Doing that
  outside a browser means inventing device details, which this project does not
  do. Decoding the Protocol Buffers responses is not implemented either.
- **The throughput targets do not fit the advertised limits.** Captured responses
  advertise 90 lookups and 10 searches with a 60-second reset. The targets are
  1,200 and 300 a minute. The client stops sending when a limit is used up, and
  uses at most one proxy rather than spreading requests over the pool.
- **The mock is looser than the captures.** It matches anywhere in a lookup label,
  while captured lookups only show prefix matches. Its page size and cursor format
  are its own.
- **Labels and post fields differ, as they do upstream.** Lookups return `#tag` and
  `@name`; posts return `tag` and `name`.
- **The API has no authentication** and listens on 127.0.0.1 only.
