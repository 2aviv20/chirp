// Package search finds posts by place, hashtag or text. It knows nothing about
// HTTP or where the data comes from.
package search

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"chirp-api/internal/model"
)

var (
	// ErrInvalidFilter means the query did not have exactly one filter.
	ErrInvalidFilter = errors.New("exactly one of place, hashtag or text is required")
	// ErrInvalidCursor means the provider rejected the cursor.
	ErrInvalidCursor = errors.New("the cursor is invalid")
)

// Query is a search for posts. Exactly one of PlaceID, HashtagID and Text must
// be set: whether the upstream can combine them is unverified.
type Query struct {
	PlaceID   *int64
	HashtagID *int64
	Text      string
	// Cursor is a Page.NextCursor from an earlier search with the same filter.
	// Empty asks for the first page.
	Cursor string
}

// Provider is a source of posts. Implementations must be safe for concurrent
// use, honour ctx, and return ErrInvalidCursor for a cursor they reject.
type Provider interface {
	Search(ctx context.Context, query Query) (model.Page[model.Post], error)
}

// Service runs searches against a Provider.
type Service struct {
	provider Provider
}

// NewService returns a Service backed by provider.
func NewService(provider Provider) *Service {
	return &Service{provider: provider}
}

// Search returns one page of posts.
func (s *Service) Search(ctx context.Context, query Query) (model.Page[model.Post], error) {
	query.Text = strings.TrimSpace(query.Text)
	filters := 0
	for _, set := range []bool{query.PlaceID != nil, query.HashtagID != nil, query.Text != ""} {
		if set {
			filters++
		}
	}
	if filters != 1 {
		return model.Page[model.Post]{}, ErrInvalidFilter
	}
	page, err := s.provider.Search(ctx, query)
	if err != nil {
		return model.Page[model.Post]{}, fmt.Errorf("provider search: %w", err)
	}
	return page, nil
}
