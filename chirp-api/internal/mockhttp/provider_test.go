package mockhttp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chirp-api/internal/lookup"
)

var _ lookup.Provider = (*Provider)(nil)

func serve(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	provider, err := New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

func TestLookupRequestAndMapping(t *testing.T) {
	provider := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != lookupPath || r.URL.Query().Get("q") != "a&b שלום" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		io.WriteString(w, `{"items":[
			{"id":7,"label":"@u","type":"user","count":0},
			{"id":8,"label":"#t","type":"hashtag"},
			{"id":9,"label":"P","type":"place","count":3},
			{"id":10,"label":"Q","type":"place","count":4}]}`)
	})
	got, err := provider.Lookup(context.Background(), "a&b שלום")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.People) != 1 || got.People[0].ID != 7 || got.People[0].Label != "@u" ||
		got.People[0].Count == nil || *got.People[0].Count != 0 {
		t.Errorf("people = %+v", got.People)
	}
	if len(got.Hashtags) != 1 || got.Hashtags[0].ID != 8 || got.Hashtags[0].Label != "#t" || got.Hashtags[0].Count != nil {
		t.Errorf("hashtags = %+v", got.Hashtags)
	}
	if len(got.Places) != 2 || got.Places[0].ID != 9 || got.Places[1].ID != 10 || *got.Places[1].Count != 4 {
		t.Errorf("places = %+v", got.Places)
	}
}

func TestLookupWithNoItems(t *testing.T) {
	provider := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"items":[]}`) })
	got, err := provider.Lookup(context.Background(), "x")
	if err != nil || len(got.Places)+len(got.Hashtags)+len(got.People) != 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestLookupRejectsBadResponses(t *testing.T) {
	for name, tc := range map[string]struct {
		status     int
		body, want string
	}{
		"error status":  {503, `{"items":[]}`, "status 503"},
		"empty body":    {200, "", "parse response"},
		"broken JSON":   {200, `{"items":[`, "parse response"},
		"other JSON":    {200, `{"synthetic":true}`, "no items list"},
		"string ID":     {200, `{"items":[{"id":"1","label":"a","type":"place"}]}`, "parse response"},
		"missing ID":    {200, `{"items":[{"label":"a","type":"place"}]}`, "no id or label"},
		"missing label": {200, `{"items":[{"id":1,"type":"place"}]}`, "no id or label"},
		"unknown type":  {200, `{"items":[{"id":1,"label":"a","type":"other"}]}`, "unknown type"},
		"too large":     {200, strings.Repeat(" ", maxResponseSize+1), "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			provider := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			if _, err := provider.Lookup(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestLookupDoesNotFollowRedirects(t *testing.T) {
	requests := 0
	provider := serve(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	if _, err := provider.Lookup(context.Background(), "x"); err == nil || requests != 1 {
		t.Errorf("err = %v after %d requests", err, requests)
	}
}

func TestNewAllowsOnlyLoopback(t *testing.T) {
	for _, url := range []string{"http://127.0.0.1:8081", "http://localhost:8081", "http://[::1]:8081"} {
		if _, err := New(url); err != nil {
			t.Errorf("%s: %v", url, err)
		}
	}
	for _, url := range []string{
		"", "127.0.0.1:8081", "https://127.0.0.1", "http://example.com", "http://192.168.0.1",
		"http://0.0.0.0:8081", "http://localhost.example.com", "http://127.0.0.1@example.com",
	} {
		if _, err := New(url); err == nil {
			t.Errorf("%s: expected an error", url)
		}
	}
}
