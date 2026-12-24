// Package httpapi exposes the search and lookup services as a JSON API. It only
// translates between HTTP and those packages.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"chirp-api/internal/lookup"
	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

// providerTimeout bounds how long one request waits for the provider.
const providerTimeout = 10 * time.Second

// Searcher is the search logic this package needs.
type Searcher interface {
	Search(ctx context.Context, query search.Query) (model.Page[model.Post], error)
}

// Finder is the lookup logic this package needs.
type Finder interface {
	Places(ctx context.Context, text string) ([]model.Place, error)
	Hashtags(ctx context.Context, text string) ([]model.Hashtag, error)
	People(ctx context.Context, text string) ([]model.Person, error)
}

type postJSON struct {
	ID          int64      `json:"id"`
	Text        string     `json:"text"`
	Author      authorJSON `json:"author"`
	Place       *placeJSON `json:"place,omitempty"`
	Hashtags    []string   `json:"hashtags"`
	CreatedAt   time.Time  `json:"created_at"`
	Likes       int64      `json:"likes"`
	Replies     int64      `json:"replies"`
	Reposts     *int64     `json:"reposts,omitempty"`
	Impressions int64      `json:"impressions"`
}

type authorJSON struct {
	ID     int64  `json:"id"`
	Handle string `json:"handle"`
}

type placeJSON struct {
	ID   int64   `json:"id"`
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
}

// matchJSON is the shape of a place, hashtag or person.
type matchJSON struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Count *int64 `json:"count,omitempty"`
}

type dataJSON[T any] struct {
	Data       []T    `json:"data"`
	NextCursor string `json:"next_cursor,omitempty"`
	Total      *int64 `json:"total,omitempty"`
}

type errorJSON struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type handler struct {
	searcher Searcher
	logger   *slog.Logger
}

// New returns the API's routes.
func New(searcher Searcher, finder Finder, logger *slog.Logger) http.Handler {
	h := &handler{searcher: searcher, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("GET /v1/search", h.search)
	mux.HandleFunc("GET /v1/places", find(h, finder.Places, func(p model.Place) matchJSON { return matchJSON(p) }))
	mux.HandleFunc("GET /v1/hashtags", find(h, finder.Hashtags, func(t model.Hashtag) matchJSON { return matchJSON(t) }))
	mux.HandleFunc("GET /v1/people", find(h, finder.People, func(p model.Person) matchJSON { return matchJSON(p) }))
	// These keep 405 and 404 responses in the JSON error format.
	for _, path := range []string{"/health", "/v1/search", "/v1/places", "/v1/hashtags", "/v1/people"} {
		mux.HandleFunc(path, h.methodNotAllowed)
	}
	mux.HandleFunc("/", h.notFound)
	return mux
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	h.write(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) search(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	query := search.Query{Text: params.Get("q"), Cursor: params.Get("cursor")}
	for name, target := range map[string]**int64{"place_id": &query.PlaceID, "hashtag_id": &query.HashtagID} {
		id, err := parseID(params, name)
		if err != nil {
			h.writeError(w, http.StatusBadRequest, "invalid_query", "place_id and hashtag_id must be integers")
			return
		}
		*target = id
	}

	ctx, cancel := context.WithTimeout(r.Context(), providerTimeout)
	defer cancel()
	page, err := h.searcher.Search(ctx, query)
	if err != nil {
		h.serviceError(w, r, err)
		return
	}
	h.write(w, http.StatusOK, dataJSON[postJSON]{
		Data:       convert(page.Items, toPostJSON),
		NextCursor: page.NextCursor,
		Total:      page.Total,
	})
}

// parseID returns nil if the parameter is absent.
func parseID(params url.Values, name string) (*int64, error) {
	if !params.Has(name) {
		return nil, nil
	}
	id, err := strconv.ParseInt(params.Get(name), 10, 64)
	return &id, err
}

func toPostJSON(post model.Post) postJSON {
	hashtags := post.Hashtags
	if hashtags == nil {
		hashtags = []string{} // encodes as [] rather than null
	}
	return postJSON{
		ID:          post.ID,
		Text:        post.Text,
		Author:      authorJSON(post.Author),
		Place:       (*placeJSON)(post.Place),
		Hashtags:    hashtags,
		CreatedAt:   post.CreatedAt,
		Likes:       post.Likes,
		Replies:     post.Replies,
		Reposts:     post.Reposts,
		Impressions: post.Impressions,
	}
}

// find returns the handler for one kind of lookup.
func find[T any](h *handler, lookupKind func(context.Context, string) ([]T, error), toJSON func(T) matchJSON) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), providerTimeout)
		defer cancel()

		matches, err := lookupKind(ctx, r.URL.Query().Get("q"))
		if err != nil {
			h.serviceError(w, r, err)
			return
		}
		h.write(w, http.StatusOK, dataJSON[matchJSON]{Data: convert(matches, toJSON)})
	}
}

// convert never returns nil, so no items encodes as [] rather than null.
func convert[T, J any](items []T, toJSON func(T) J) []J {
	converted := make([]J, len(items))
	for i, item := range items {
		converted[i] = toJSON(item)
	}
	return converted
}

// serviceError reports an error from the search or lookup service.
func (h *handler) serviceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case r.Context().Err() != nil: // the client has gone
	case errors.Is(err, search.ErrInvalidFilter):
		h.writeError(w, http.StatusBadRequest, "invalid_query", "use exactly one of place_id, hashtag_id or q")
	case errors.Is(err, search.ErrInvalidCursor):
		h.writeError(w, http.StatusBadRequest, "invalid_cursor", "the cursor is invalid")
	case errors.Is(err, lookup.ErrEmptyQuery):
		h.writeError(w, http.StatusBadRequest, "invalid_query", "the q parameter must not be empty")
	case errors.Is(err, model.ErrUnsupported):
		h.writeError(w, http.StatusNotImplemented, "not_supported", "the configured provider does not support this")
	case errors.Is(err, model.ErrRateLimited):
		h.logger.Warn("provider rate limit reached", "path", r.URL.Path)
		h.writeError(w, http.StatusServiceUnavailable, "rate_limited", "the provider's rate limit was reached; try again later")
	case errors.Is(err, context.DeadlineExceeded):
		h.logger.Error("provider timed out", "path", r.URL.Path, "error", err)
		h.writeError(w, http.StatusGatewayTimeout, "provider_timeout", "the provider took too long")
	default:
		// The cause is logged, not returned: it may contain provider details.
		h.logger.Error("provider failed", "path", r.URL.Path, "error", err)
		h.writeError(w, http.StatusBadGateway, "provider_error", "the provider failed")
	}
}

func (h *handler) methodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", "GET, HEAD")
	h.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "use GET")
}

func (h *handler) notFound(w http.ResponseWriter, _ *http.Request) {
	h.writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
}

func (h *handler) writeError(w http.ResponseWriter, status int, code, message string) {
	h.write(w, status, errorJSON{Error: errorDetail{Code: code, Message: message}})
}

func (h *handler) write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		h.logger.Warn("write response", "error", err)
	}
}
