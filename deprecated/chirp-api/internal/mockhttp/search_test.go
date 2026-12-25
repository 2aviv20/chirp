package mockhttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

var _ search.Provider = (*Provider)(nil)

func TestSearchRequests(t *testing.T) {
	id := int64(9007199254740993)
	for _, tc := range []struct {
		query search.Query
		want  string
	}{
		{search.Query{PlaceID: &id}, `{"place_id":9007199254740993}`},
		{search.Query{HashtagID: &id, Cursor: "a+/="}, `{"hashtag_id":9007199254740993,"cursor":"a+/="}`},
		{search.Query{Text: `שלום "x"`}, `{"q":"שלום \"x\""}`},
	} {
		provider := serve(t, func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || r.URL.Path != searchPath || r.URL.RawQuery != "" ||
				r.Header.Get("Content-Type") != "application/json" || string(body) != tc.want {
				t.Errorf("request = %s %s %s, want body %s", r.Method, r.URL, body, tc.want)
			}
			io.WriteString(w, `{"items":[]}`)
		})
		page, err := provider.Search(context.Background(), tc.query)
		if err != nil || len(page.Items) != 0 || page.NextCursor != "" || page.Total != nil {
			t.Errorf("got %+v, %v", page, err)
		}
	}
}

func TestSearchMapsEveryField(t *testing.T) {
	provider := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"total":9,"next_cursor":"n==","items":[
			{"id":1,"text":"t","author":{"id":2,"handle":"h"},"place":{"id":3,"name":"p","lat":1.5,"lng":-2},
			 "hashtags":["a","b"],"created_at":1767225600,"likes":4,"replies":5,"reposts":6,"impressions":7},
			{"id":8,"author":{"id":2,"handle":"h"},"created_at":0}]}`)
	})
	total, reposts := int64(9), int64(6)
	author := model.Author{ID: 2, Handle: "h"}
	want := model.Page[model.Post]{
		Items: []model.Post{
			{
				ID: 1, Text: "t", Author: author, Place: &model.PostPlace{ID: 3, Name: "p", Lat: 1.5, Lng: -2},
				Hashtags: []string{"a", "b"}, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
				Likes: 4, Replies: 5, Reposts: &reposts, Impressions: 7,
			},
			{ID: 8, Author: author, CreatedAt: time.Unix(0, 0).UTC()},
		},
		NextCursor: "n==", Total: &total,
	}
	got, err := provider.Search(context.Background(), search.Query{Text: "x"})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

func TestSearchErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"other 400":     {400, `{"error":{"code":"invalid_request"}}`, "invalid_request"},
		"plain 500":     {500, "oops", "status 500"},
		"empty body":    {200, "", "parse response"},
		"no items":      {200, `{}`, "no items list"},
		"no id":         {200, `{"items":[{"author":{},"created_at":1}]}`, "post 0"},
		"no author":     {200, `{"items":[{"id":1,"created_at":1}]}`, "post 0"},
		"no created_at": {200, `{"items":[{"id":1,"author":{}}]}`, "post 0"},
	} {
		provider := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		})
		_, err := provider.Search(context.Background(), search.Query{Text: "x"})
		if err == nil || !strings.Contains(err.Error(), tc.want) || errors.Is(err, search.ErrInvalidCursor) {
			t.Errorf("%s: err = %v, want it to contain %q", name, err, tc.want)
		}
	}
}

func TestSearchReportsInvalidCursor(t *testing.T) {
	provider := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"code":"invalid_cursor","message":"m"}}`)
	})
	if _, err := provider.Search(context.Background(), search.Query{Text: "x", Cursor: "c"}); !errors.Is(err, search.ErrInvalidCursor) {
		t.Errorf("err = %v", err)
	}
}
