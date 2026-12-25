package upstream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"chirp-api/internal/config"
)

// authServer accepts a session request only if it has the documented key header
// and the same method, path and empty body as the captured request. It answers
// like the live service: 201 with a token, or 403 with "forbidden".
func authServer(t *testing.T, key string) (url string, requests *int) {
	t.Helper()
	requests = new(int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/session" ||
			r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(body) != 0 {
			t.Errorf("wrong format: %s %s, length %d, encoding %v", r.Method, r.URL.Path, r.ContentLength, r.TransferEncoding)
		}
		// Exactly these headers: the client says what it is and nothing more.
		want := http.Header{
			"User-Agent":      {"chirp-api/1.0"},
			"Accept":          {"application/json"},
			"Accept-Encoding": {"gzip"}, // added by net/http
			"Content-Length":  {"0"},
			"X-Tester":        r.Header["X-Tester"], // checked below
		}
		if !reflect.DeepEqual(r.Header, want) {
			var names []string
			for name := range r.Header {
				names = append(names, name)
			}
			t.Errorf("unexpected headers %v, User-Agent %q, Accept %q", names, r.UserAgent(), r.Header["Accept"])
		}
		// The key belongs in x-tester and nowhere else.
		if strings.Contains(r.RequestURI, key) {
			t.Error("the key is in the URL")
		}
		for name, values := range r.Header {
			if name != "X-Tester" && strings.Contains(strings.Join(values, " "), key) {
				t.Errorf("the key is in the %s header", name)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if sent := r.Header.Values("x-tester"); len(sent) != 1 || sent[0] != key {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"forbidden"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"token":"synthetic","ttlMs":1200000}`)
	}))
	t.Cleanup(server.Close)
	return server.URL, requests
}

// The key is followed from the environment variable to the request, as in main.
func TestKeyFromEnvironmentAuthenticates(t *testing.T) {
	const serverKey = "Dummy0Key1For2Tests3Only" // 24 characters, like a real key
	for name, tc := range map[string]struct {
		key  string
		want error
	}{
		"right key":  {serverKey, nil},
		"wrong key":  {"Dummy0Key1For2Tests3Nope", ErrForbidden},
		"wrong case": {strings.ToLower(serverKey), ErrForbidden},
		"cut off":    {serverKey[:23], ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CHIRP_PROVIDER", "upstream")
			t.Setenv("TESTER_KEY", tc.key)
			t.Setenv("CHIRP_PROXY", "")
			t.Setenv("CHIRP_PORT", "")
			cfg, err := config.Load(os.Getenv)
			if err != nil {
				t.Fatal(err)
			}
			url, requests := authServer(t, serverKey)
			client, err := newClient(url, cfg.TesterKey, cfg.Proxy, discard)
			if err != nil {
				t.Fatal(err)
			}
			if err := client.CheckAccess(context.Background()); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if *requests != 1 {
				t.Errorf("sent %d requests, want 1", *requests)
			}
		})
	}
}
