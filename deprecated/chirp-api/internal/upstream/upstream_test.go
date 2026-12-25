package upstream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"chirp-api/internal/config"
	"chirp-api/internal/lookup"
	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

var (
	_ lookup.Provider = (*Client)(nil)
	_ search.Provider = (*Client)(nil)
)

const dummyKey = "dummy-key-for-tests"

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// serve starts a local server and counts the requests it receives.
func serve(t *testing.T, handler http.HandlerFunc) (*Client, *int) {
	t.Helper()
	requests := new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := newClient(server.URL, config.NewSecret(dummyKey), config.Secret{}, discard)
	if err != nil {
		t.Fatal(err)
	}
	return client, requests
}

func respond(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func TestCheckAccess(t *testing.T) {
	client, requests := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.String() != sessionPath || r.Header.Get("x-tester") != dummyKey {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		respond(http.StatusCreated, `{"token":"synthetic","ttlMs":1000}`, "ratelimit-remaining", "5")(w, r)
	})
	for range 2 {
		if err := client.CheckAccess(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if *requests != 2 {
		t.Errorf("sent %d requests", *requests)
	}
}

func TestErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		is      error  // the expected error, or nil
		text    string // text the error must contain
	}{
		"401":          {respond(401, "SENTINEL"), ErrUnauthorized, ""},
		"403":          {respond(403, "SENTINEL"), ErrForbidden, ""},
		"429":          {respond(429, "SENTINEL"), model.ErrRateLimited, ""},
		"500":          {respond(500, "SENTINEL"), nil, "status 500"},
		"redirect":     {respond(302, "", "Location", "/elsewhere"), nil, "status 302"},
		"not JSON":     {respond(201, "SENTINEL"), nil, "unexpected response"},
		"wrong type":   {respond(201, `{"token":["SENTINEL"]}`), nil, "unexpected response"},
		"no token":     {respond(201, `{}`), nil, "unexpected response"},
		"too large":    {respond(200, strings.Repeat(" ", maxResponseSize+1)), nil, "too large"},
		"disconnected": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, nil, "open session"},
	} {
		client, requests := serve(t, tc.handler)
		err := client.CheckAccess(context.Background())
		if err == nil || (tc.is != nil && !errors.Is(err, tc.is)) || !strings.Contains(err.Error(), tc.text) {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), "SENTINEL") || strings.Contains(err.Error(), dummyKey) {
			t.Errorf("%s: the error leaks: %v", name, err)
		}
		if *requests != 1 {
			t.Errorf("%s: sent %d requests, want 1", name, *requests)
		}
	}
}

func TestRateLimitsPauseTheClient(t *testing.T) {
	session := `{"token":"synthetic"}`
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		pause   time.Duration
	}{
		"last allowed request": {respond(201, session, "ratelimit-remaining", "0", "ratelimit-reset", "30"), 30 * time.Second},
		"429 with reset":       {respond(429, "", "ratelimit-reset", "20"), 20 * time.Second},
		"429 with retry-after": {respond(429, "", "retry-after", "10"), 10 * time.Second},
		"429 without headers":  {respond(429, ""), defaultPause},
		"unusable reset":       {respond(429, "", "ratelimit-reset", "soon"), defaultPause},
		"huge reset":           {respond(429, "", "ratelimit-reset", "999999999"), maxPause},
	} {
		client, requests := serve(t, tc.handler)
		now := time.Unix(1000, 0)
		client.now = func() time.Time { return now }
		_ = client.CheckAccess(context.Background())

		now = now.Add(tc.pause - time.Millisecond)
		if err := client.CheckAccess(context.Background()); !errors.Is(err, model.ErrRateLimited) || *requests != 1 {
			t.Errorf("%s: during the pause: err = %v after %d requests", name, err, *requests)
		}
		now = now.Add(time.Millisecond)
		_ = client.CheckAccess(context.Background())
		if *requests != 2 {
			t.Errorf("%s: after the pause: %d requests, want 2", name, *requests)
		}
	}
}

func TestLookupAndSearchAreUnsupportedAndSendNothing(t *testing.T) {
	client, requests := serve(t, respond(200, ""))
	if _, err := client.Lookup(context.Background(), "x"); !errors.Is(err, model.ErrUnsupported) {
		t.Errorf("lookup: err = %v", err)
	}
	if _, err := client.Search(context.Background(), search.Query{Text: "x"}); !errors.Is(err, model.ErrUnsupported) {
		t.Errorf("search: err = %v", err)
	}
	if *requests != 0 {
		t.Errorf("sent %d requests", *requests)
	}
}

func TestRequestsUseTheProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth()
		if r.URL.Host != "upstream.test" || user != "user" || password != "pass:word" {
			t.Errorf("proxy got host %q, user %q", r.URL.Host, user)
		}
		respond(201, `{"token":"synthetic"}`)(w, r)
	}))
	defer proxy.Close()
	address, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	client, err := newClient("http://upstream.test", config.NewSecret(dummyKey), config.NewSecret(address.Host+":user:pass:word"), logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CheckAccess(context.Background()); err != nil {
		t.Error(err)
	}
	if !strings.Contains(logs.String(), "proxy_set=true") || strings.Contains(logs.String(), "pass") {
		t.Errorf("log = %s", logs.String())
	}
}

func TestNewValidatesWithoutLeaking(t *testing.T) {
	key := config.NewSecret(dummyKey)
	if _, err := New(config.Secret{}, config.Secret{}, discard); err == nil {
		t.Error("a missing key was accepted")
	}
	for _, proxy := range []string{
		"SENTINEL", "SENTINEL:80", "SENTINEL:80:user", "SENTINEL:port:user:pass", "SENTINEL:0:user:pass",
		"SENTINEL:65536:user:pass", ":80:user:SENTINEL", "SENTINEL:80::pass", "SENTINEL:80:user:",
	} {
		_, err := New(key, config.NewSecret(proxy), discard)
		if err == nil || strings.Contains(err.Error(), "SENTINEL") {
			t.Errorf("%s: err = %v", proxy, err)
		}
	}
	client, err := New(key, config.NewSecret("proxy.test:80:user:pass"), discard)
	if err != nil || client.base != "https://chirp.clerix.io" {
		t.Errorf("client = %v, err = %v", client != nil, err)
	}
}

func TestDiagnosticsAreUsefulAndSafe(t *testing.T) {
	secretHeaders := []string{
		"Set-Cookie", "id=SENTINEL", "X-Session", "SENTINEL", "X-Request-Id", "SENTINEL", "Location", "/?t=SENTINEL",
	}
	for name, tc := range map[string]struct {
		handler http.HandlerFunc
		want    []string
	}{
		"blocked": {
			respond(403, "SENTINEL "+dummyKey, append(secretHeaders, "Content-Type", "text/html; charset=SENTINEL",
				"ratelimit-limit", "90", "ratelimit-remaining", "89", "ratelimit-reset", "60", "ratelimit-scope", "ip-device",
				"retry-after", "5")...),
			[]string{
				"level=WARN", "method=POST", "path=" + sessionPath, "status=403", "content_type=text/html", "duration=",
				"tester_key_set=true", "proxy_set=false", "ratelimit-limit=90", "ratelimit-remaining=89",
				"ratelimit-reset=60", "ratelimit-scope=ip-device", "retry-after=5",
			},
		},
		"success": {
			respond(201, `{"token":"SENTINEL"}`, append(secretHeaders, "Content-Type", "application/json")...),
			[]string{"level=INFO", "status=201", "content_type=application/json"},
		},
		"odd headers": {
			respond(500, "", "Content-Type", "/SENTINEL", "ratelimit-scope", "SENTINEL{}", "ratelimit-limit", "SENTINEL"+strings.Repeat("1", 40)),
			[]string{"status=500", `content_type="missing or invalid"`, "ratelimit-scope=invalid", "ratelimit-limit=invalid"},
		},
		"no response": {
			func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
			[]string{"level=WARN", "got no response", "duration=", "tester_key_set=true"},
		},
	} {
		client, requests := serve(t, tc.handler)
		var logs bytes.Buffer
		client.logger = slog.New(slog.NewTextHandler(&logs, nil))
		_ = client.CheckAccess(context.Background())

		for _, want := range tc.want {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("%s: log has no %s: %s", name, want, logs.String())
			}
		}
		if strings.Contains(logs.String(), "SENTINEL") || strings.Contains(logs.String(), dummyKey) {
			t.Errorf("%s: the log leaks: %s", name, logs.String())
		}
		if lines := strings.Count(logs.String(), "\n"); lines != 1 || *requests != 1 {
			t.Errorf("%s: %d log lines for %d requests, want 1 and 1", name, lines, *requests)
		}
	}
}
