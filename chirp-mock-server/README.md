# Mock server

A local HTTP server for integration tests. It serves synthetic JSON fixtures
and simulates slow, broken and failing responses. It uses only the Go standard
library, makes no outbound requests, and is not modelled on any real API.

## Run

Needs Go 1.22 or later. From this directory:

```
go run ./cmd/mockserver
```

It listens on `http://127.0.0.1:8081`. Only the port can be changed, not the host.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-port` | `8081` | Port; `0` picks a free one and logs it |
| `-fixtures` | `testdata` | Fixture directory |
| `-mode` | `normal` | Default mode (see below) |
| `-status` | `0` | Default status; `0` means 500 in error mode, otherwise 200 |
| `-delay` | `0` | Default delay, up to `1m` |
| `-timeout-hold` | `1m` | How long timeout mode waits before dropping the connection |

## Fixtures

The file path is the URL path: `testdata/nested/example.json` is served at
`/nested/example`. Any HTTP method works. Files must hold a JSON object or
array and are read once, so restart after changing them. Use synthetic data only.

`/_mock/health` always returns 200.

### Filtering and paging

A fixture is returned whole unless it has a rules file next to it. For
`people.json`, that is `people.rules.json`:

```json
{
  "list": "items",
  "filters": [
    {"param": "name", "field": "name", "match": "contains"},
    {"param": "team", "field": "team.id", "match": "equals"}
  ],
  "paging": {
    "size": 2,
    "cursor_param": "cursor",
    "next_cursor_field": "next_cursor",
    "total_field": "total"
  }
}
```

- `list` names the response field that holds the items.
- Parameters come from the query string or, failing that, from a JSON request
  body. An absent parameter does not filter. Several filters must all match.
- `match` is one of:
  - `contains`: case-insensitive partial match.
  - `words`: every word appears, in any order, ignoring case.
  - `equals`: exact match. If the field is a list, one element must match.
- `paging` is optional, and so is its `total_field`. The next cursor is left out
  on the last page. Cursors are this mock's own format, so treat them as opaque.
- Item fields starting with `_` can be matched but are never sent.

A bad cursor returns 400 with code `invalid_cursor`. An unusable body or
parameter returns 400 with code `invalid_request`. Every scenario below still
works on fixtures with rules.

## Scenarios

Flags set the behaviour for every request. Query parameters override it for one:

| Parameter | Example |
| --- | --- |
| `mock_mode` | `normal`, `empty`, `malformed`, `timeout`, `error` |
| `mock_status` | `429` (200 to 599; error mode needs 5xx) |
| `mock_delay` | `250ms` |

```
curl "http://127.0.0.1:8081/example?mock_status=429&mock_delay=250ms"
curl "http://127.0.0.1:8081/example?mock_mode=malformed"
```

- `empty`: a zero-length body.
- `malformed`: the fixture cut in half, so it never parses. Statuses 204 and
  304 are rejected because they cannot carry a body.
- `timeout`: no response, then a dropped connection. The status is ignored.
- `error`: a 5xx status with a JSON error body.

An invalid `mock_` parameter returns 400 with code `invalid_scenario`. An
unknown path returns 404 with code `fixture_not_found`.

## Credentials

The server never checks credentials. It logs only the method, path, status and
duration, never headers, query strings or bodies. Do not send it real ones.

## Test

```
go vet ./...
go test ./...
go test -run "^$" -bench "."
```

The tests use `httptest` on free loopback ports, so they need no running server
and no network. To include the race detector, run `go test -race ./...`; it
needs cgo and a C compiler such as gcc.
