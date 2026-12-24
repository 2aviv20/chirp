package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"chirp-api/internal/lookup"
	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

type searcherFunc func(context.Context, search.Query) (model.Page[model.Post], error)

func (f searcherFunc) Search(ctx context.Context, q search.Query) (model.Page[model.Post], error) {
	return f(ctx, q)
}

func returns(page model.Page[model.Post], err error) Searcher {
	return searcherFunc(func(context.Context, search.Query) (model.Page[model.Post], error) { return page, err })
}

func fails(err error) Searcher { return returns(model.Page[model.Post]{}, err) }

func do(searcher Searcher, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	New(searcher, finder{}, logger).ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestResponses(t *testing.T) {
	total, reposts := int64(2), int64(0)
	page := returns(model.Page[model.Post]{
		Items: []model.Post{
			{
				ID: 1, Text: "a", Author: model.Author{ID: 2, Handle: "h"},
				Place:    &model.PostPlace{ID: 3, Name: "p", Lat: 1.5, Lng: -2},
				Hashtags: []string{"t"}, CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Likes: 4, Replies: 5, Reposts: &reposts, Impressions: 6,
			},
			{ID: 7, CreatedAt: time.Unix(0, 0).UTC()},
		},
		NextCursor: "n==", Total: &total,
	}, nil)
	none := fails(nil)
	for _, tc := range []struct {
		name, method, target string
		searcher             Searcher
		status               int
		body                 string
	}{
		{"health", "GET", "/health", none, 200, `{"status":"ok"}`},
		{"page", "GET", "/v1/search?q=x", page, 200, `{"data":[` +
			`{"id":1,"text":"a","author":{"id":2,"handle":"h"},"place":{"id":3,"name":"p","lat":1.5,"lng":-2},` +
			`"hashtags":["t"],"created_at":"2026-01-02T03:04:05Z","likes":4,"replies":5,"reposts":0,"impressions":6},` +
			`{"id":7,"text":"","author":{"id":0,"handle":""},"hashtags":[],"created_at":"1970-01-01T00:00:00Z",` +
			`"likes":0,"replies":0,"impressions":0}],"next_cursor":"n==","total":2}`},
		{"no results", "GET", "/v1/search?q=x", none, 200, `{"data":[]}`},
		{"invalid filter", "GET", "/v1/search", fails(search.ErrInvalidFilter), 400,
			`{"error":{"code":"invalid_query","message":"use exactly one of place_id, hashtag_id or q"}}`},
		{"invalid cursor", "GET", "/v1/search?q=x&cursor=c", fails(fmt.Errorf("w: %w", search.ErrInvalidCursor)), 400,
			`{"error":{"code":"invalid_cursor","message":"the cursor is invalid"}}`},
		{"provider error", "GET", "/v1/search?q=x", fails(errors.New("internal detail")), 502,
			`{"error":{"code":"provider_error","message":"the provider failed"}}`},
		{"provider timeout", "GET", "/v1/search?q=x", fails(fmt.Errorf("w: %w", context.DeadlineExceeded)), 504,
			`{"error":{"code":"provider_timeout","message":"the provider took too long"}}`},
		{"wrong method", "POST", "/v1/search?q=x", none, 405,
			`{"error":{"code":"method_not_allowed","message":"use GET"}}`},
		{"unknown path", "GET", "/nope", none, 404,
			`{"error":{"code":"not_found","message":"no such endpoint"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(tc.searcher, tc.method, tc.target)
			if rec.Code != tc.status {
				t.Errorf("status = %d, want %d", rec.Code, tc.status)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tc.body {
				t.Errorf("body = %s, want %s", got, tc.body)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("content type = %q", got)
			}
		})
	}
}

func TestSearchParameters(t *testing.T) {
	id := int64(12)
	for params, want := range map[string]search.Query{
		"q=%D7%A9%D7%9C%D7%95%D7%9D+world": {Text: "שלום world"},
		"place_id=12&cursor=a%2B%2F%3D":    {PlaceID: &id, Cursor: "a+/="},
		"hashtag_id=12":                    {HashtagID: &id},
	} {
		rec := do(searcherFunc(func(ctx context.Context, got search.Query) (model.Page[model.Post], error) {
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: query = %+v", params, got)
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Error("search has no deadline")
			}
			return model.Page[model.Post]{}, nil
		}), "GET", "/v1/search?"+params)
		if rec.Code != 200 {
			t.Errorf("%s: status = %d", params, rec.Code)
		}
	}
}

func TestSearchRejectsBadIDs(t *testing.T) {
	searcher := searcherFunc(func(context.Context, search.Query) (model.Page[model.Post], error) {
		t.Error("searcher was called")
		return model.Page[model.Post]{}, nil
	})
	for _, params := range []string{"place_id=", "place_id=abc", "hashtag_id=1.5", "hashtag_id=9223372036854775808"} {
		rec := do(searcher, "GET", "/v1/search?"+params)
		if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"invalid_query"`) {
			t.Errorf("%s: got %d %s", params, rec.Code, rec.Body)
		}
	}
}

func TestProviderErrorIsLogged(t *testing.T) {
	var logs bytes.Buffer
	handler := New(fails(errors.New("internal detail")), finder{}, slog.New(slog.NewTextHandler(&logs, nil)))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v1/search?q=x", nil))
	if !strings.Contains(logs.String(), "internal detail") {
		t.Errorf("log = %q", logs.String())
	}
}

type finder struct {
	matches lookup.Matches
	err     error
}

func (f finder) Places(context.Context, string) ([]model.Place, error) {
	return f.matches.Places, f.err
}

func (f finder) Hashtags(context.Context, string) ([]model.Hashtag, error) {
	return f.matches.Hashtags, f.err
}

func (f finder) People(context.Context, string) ([]model.Person, error) {
	return f.matches.People, f.err
}

func TestLookupResponses(t *testing.T) {
	count := int64(0)
	found := finder{matches: lookup.Matches{
		Places:   []model.Place{{ID: 1, Label: "P", Count: &count}},
		Hashtags: []model.Hashtag{{ID: 2, Label: "#t"}},
		People:   []model.Person{{ID: 3, Label: "@u"}},
	}}
	for _, tc := range []struct {
		name, method, target string
		finder               finder
		status               int
		body                 string
	}{
		{"places", "GET", "/v1/places?q=x", found, 200, `{"data":[{"id":1,"label":"P","count":0}]}`},
		{"hashtags", "GET", "/v1/hashtags?q=x", found, 200, `{"data":[{"id":2,"label":"#t"}]}`},
		{"people", "GET", "/v1/people?q=x", found, 200, `{"data":[{"id":3,"label":"@u"}]}`},
		{"none", "GET", "/v1/people?q=x", finder{}, 200, `{"data":[]}`},
		{"empty query", "GET", "/v1/places", finder{err: lookup.ErrEmptyQuery}, 400,
			`{"error":{"code":"invalid_query","message":"the q parameter must not be empty"}}`},
		{"provider error", "GET", "/v1/places?q=x", finder{err: errors.New("internal detail")}, 502,
			`{"error":{"code":"provider_error","message":"the provider failed"}}`},
		{"unsupported", "GET", "/v1/places?q=x", finder{err: fmt.Errorf("w: %w", model.ErrUnsupported)}, 501,
			`{"error":{"code":"not_supported","message":"the configured provider does not support this"}}`},
		{"rate limited", "GET", "/v1/places?q=x", finder{err: fmt.Errorf("w: %w", model.ErrRateLimited)}, 503,
			`{"error":{"code":"rate_limited","message":"the provider's rate limit was reached; try again later"}}`},
		{"provider timeout", "GET", "/v1/places?q=x", finder{err: context.DeadlineExceeded}, 504,
			`{"error":{"code":"provider_timeout","message":"the provider took too long"}}`},
		{"wrong method", "POST", "/v1/hashtags?q=x", found, 405,
			`{"error":{"code":"method_not_allowed","message":"use GET"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			New(nil, tc.finder, logger).ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != tc.status || got != tc.body {
				t.Errorf("got %d %s, want %d %s", rec.Code, got, tc.status, tc.body)
			}
		})
	}
}
