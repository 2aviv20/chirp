package mockserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func startServer(t *testing.T, opts Options) *httptest.Server {
	t.Helper()
	if opts.Fixtures == nil {
		opts.Fixtures = os.DirFS("testdata")
	}
	handler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("error body %q: %v", body, err)
	}
	if payload.Error.Message == "" {
		t.Errorf("error body %q has no message", body)
	}
	return payload.Error.Code
}

func TestServesFixturesUnchanged(t *testing.T) {
	server := startServer(t, Options{})
	for route, file := range map[string]string{
		"/example":        "testdata/example.json",
		"/example-list":   "testdata/example-list.json",
		"/nested/example": "testdata/nested/example.json",
	} {
		t.Run(route, func(t *testing.T) {
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			resp, body := get(t, server.URL+route+"?q=ignored")
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d", resp.StatusCode)
			}
			if got := resp.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("content type = %q", got)
			}
			if !bytes.Equal(body, want) {
				t.Errorf("body = %q, want %q", body, want)
			}
		})
	}
}

func TestHealthIgnoresDefaultScenario(t *testing.T) {
	server := startServer(t, Options{Default: Scenario{Mode: ModeError}})
	resp, body := get(t, server.URL+"/_mock/health")
	if resp.StatusCode != http.StatusOK || !json.Valid(body) {
		t.Errorf("got %d %q", resp.StatusCode, body)
	}
}

func TestUnknownPaths(t *testing.T) {
	server := startServer(t, Options{})
	for _, route := range []string{"/", "/missing", "/example.json", "/example/", "/..%2fgo.mod"} {
		resp, body := get(t, server.URL+route)
		if resp.StatusCode != http.StatusNotFound || errorCode(t, body) != "fixture_not_found" {
			t.Errorf("%s: got %d %q", route, resp.StatusCode, body)
		}
	}
}

func TestStatusCodes(t *testing.T) {
	server := startServer(t, Options{})
	for query, want := range map[string]int{
		"mock_status=201":                 201,
		"mock_status=204":                 204,
		"mock_status=304":                 304,
		"mock_status=429":                 429,
		"mock_mode=empty&mock_status=202": 202,
		"mock_mode=error":                 500,
		"mock_mode=error&mock_status=503": 503,
	} {
		resp, body := get(t, server.URL+"/example?"+query)
		if resp.StatusCode != want {
			t.Errorf("%s: status = %d, want %d", query, resp.StatusCode, want)
		}
		if (want == 204 || want == 304) && len(body) != 0 {
			t.Errorf("%s: unexpected body %q", query, body)
		}
	}
}

func TestBrokenBodies(t *testing.T) {
	server := startServer(t, Options{})

	if resp, body := get(t, server.URL+"/example?mock_mode=empty"); resp.StatusCode != 200 || len(body) != 0 {
		t.Errorf("empty: got %d %q", resp.StatusCode, body)
	}
	for _, route := range []string{"/example", "/example-list", "/nested/example"} {
		resp, body := get(t, server.URL+route+"?mock_mode=malformed")
		if resp.StatusCode != 200 || len(body) == 0 || json.Valid(body) {
			t.Errorf("malformed %s: got %d %q", route, resp.StatusCode, body)
		}
	}
	if _, body := get(t, server.URL+"/example?mock_mode=error"); errorCode(t, body) != "simulated_error" {
		t.Errorf("error: got %q", body)
	}
}

func TestDelay(t *testing.T) {
	server := startServer(t, Options{})
	start := time.Now()
	resp, _ := get(t, server.URL+"/example?mock_delay=60ms")
	if elapsed := time.Since(start); elapsed < 50*time.Millisecond {
		t.Errorf("responded after %s", elapsed)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

func TestTimeoutTriggersClientDeadline(t *testing.T) {
	server := startServer(t, Options{})
	client := &http.Client{Timeout: 50 * time.Millisecond}
	_, err := client.Get(server.URL + "/example?mock_mode=timeout")
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Errorf("err = %v, want a timeout", err)
	}
}

func TestTimeoutDropsConnectionAfterHold(t *testing.T) {
	server := startServer(t, Options{TimeoutHold: 20 * time.Millisecond})
	client := &http.Client{Timeout: 10 * time.Second}
	_, err := client.Get(server.URL + "/example?mock_mode=timeout")
	if err == nil {
		t.Fatal("expected a dropped connection")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Errorf("client timed out before the server dropped the connection: %v", err)
	}
}

// A waiting handler must stop when its client leaves, including when the
// request carried a body.
func TestClientDisconnectReleasesHandler(t *testing.T) {
	for _, query := range []string{"mock_mode=timeout", "mock_delay=1m"} {
		t.Run(query, func(t *testing.T) {
			handler, err := New(Options{Fixtures: os.DirFS("testdata")})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/example?"+query, strings.NewReader(`{"a":1}`))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := http.DefaultClient.Do(req); err == nil {
				t.Fatal("expected the request to be cancelled")
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("handler still waiting after the client left")
			}
		})
	}
}

func TestDefaultScenarioCanBeOverridden(t *testing.T) {
	server := startServer(t, Options{Default: Scenario{Mode: ModeError}})
	if resp, _ := get(t, server.URL+"/example"); resp.StatusCode != 500 {
		t.Errorf("default: status = %d", resp.StatusCode)
	}
	resp, body := get(t, server.URL+"/example?mock_mode=normal")
	if resp.StatusCode != 200 || !json.Valid(body) {
		t.Errorf("override: got %d %q", resp.StatusCode, body)
	}
}

func TestInvalidOverrides(t *testing.T) {
	server := startServer(t, Options{})
	for _, query := range []string{
		"mock_mode=SENTINEL", "mock_status=SENTINEL", "mock_status=100", "mock_status=600",
		"mock_delay=SENTINEL", "mock_delay=-1s", "mock_delay=61s",
		"mock_mode=error&mock_status=404", "mock_mode=malformed&mock_status=204",
		"mock_mode=malformed&mock_status=304", "mock_SENTINEL=1",
	} {
		resp, body := get(t, server.URL+"/example?"+query)
		if resp.StatusCode != http.StatusBadRequest || errorCode(t, body) != "invalid_scenario" {
			t.Errorf("%s: got %d %q", query, resp.StatusCode, body)
		}
		if bytes.Contains(body, []byte("SENTINEL")) {
			t.Errorf("%s: response echoes the input: %q", query, body)
		}
	}
}

func TestNewRejectsBadOptions(t *testing.T) {
	file := func(name, body string) fs.FS {
		return fstest.MapFS{name: {Data: []byte(body)}}
	}
	good := file("a.json", `{}`)
	for name, opts := range map[string]Options{
		"nil fixtures":     {},
		"no json files":    {Fixtures: file("a.txt", "x")},
		"missing dir":      {Fixtures: os.DirFS("does-not-exist")},
		"invalid json":     {Fixtures: file("a.json", `{"a":`)},
		"empty file":       {Fixtures: file("a.json", "")},
		"scalar":           {Fixtures: file("a.json", "12")},
		"reserved path":    {Fixtures: file("_mock/health.json", `{}`)},
		"bad mode":         {Fixtures: good, Default: Scenario{Mode: "nope"}},
		"bad status":       {Fixtures: good, Default: Scenario{Status: 99}},
		"negative timeout": {Fixtures: good, TimeoutHold: -1},
	} {
		if _, err := New(opts); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestMalformedVariantIsNeverValid(t *testing.T) {
	for _, body := range []string{`{}`, `[]`, `[1]`, " {} \n", `{"a":{"b":[1,2]}}`} {
		fixtures, err := loadFixtures(fstest.MapFS{"a.json": {Data: []byte(body)}})
		if err != nil {
			t.Fatal(err)
		}
		if got := fixtures["/a"].malformed; len(got) == 0 || json.Valid(got) {
			t.Errorf("%q truncated to %q", body, got)
		}
	}
}

func TestLogsOmitQueryHeadersAndBody(t *testing.T) {
	var logs bytes.Buffer
	handler, err := New(Options{
		Fixtures: os.DirFS("testdata"),
		Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/example?q=SENTINEL", strings.NewReader("SENTINEL"))
	req.Header.Set("X-Example", "SENTINEL")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if got := logs.String(); !strings.Contains(got, "path=/example status=200") || strings.Contains(got, "SENTINEL") {
		t.Errorf("log = %q", got)
	}
}

func TestListenIsLoopbackOnly(t *testing.T) {
	listener, err := Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if ip := listener.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		t.Errorf("listening on %s", ip)
	}
}
