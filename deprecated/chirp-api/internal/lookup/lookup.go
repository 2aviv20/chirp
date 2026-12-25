// Package lookup finds places, hashtags and people by text. Like package
// search, it knows nothing about HTTP or where the data comes from.
package lookup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"chirp-api/internal/model"
)

// ErrEmptyQuery means the lookup had no text.
var ErrEmptyQuery = errors.New("lookup text must not be empty")

// Matches holds everything one lookup found, in the provider's order.
type Matches struct {
	Places   []model.Place
	Hashtags []model.Hashtag
	People   []model.Person
}

// Provider is a source of lookup matches. A single call returns every kind,
// because that is how the researched endpoint works. Implementations must be
// safe for concurrent use and honour ctx.
type Provider interface {
	Lookup(ctx context.Context, text string) (Matches, error)
}

// Service runs lookups against a Provider.
type Service struct {
	provider Provider
}

// NewService returns a Service backed by provider.
func NewService(provider Provider) *Service {
	return &Service{provider: provider}
}

// Places returns the places matching text.
func (s *Service) Places(ctx context.Context, text string) ([]model.Place, error) {
	matches, err := s.lookup(ctx, text)
	return matches.Places, err
}

// Hashtags returns the hashtags matching text.
func (s *Service) Hashtags(ctx context.Context, text string) ([]model.Hashtag, error) {
	matches, err := s.lookup(ctx, text)
	return matches.Hashtags, err
}

// People returns the people matching text.
func (s *Service) People(ctx context.Context, text string) ([]model.Person, error) {
	matches, err := s.lookup(ctx, text)
	return matches.People, err
}

func (s *Service) lookup(ctx context.Context, text string) (Matches, error) {
	// The original client also drops one leading "#" before a lookup.
	text = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "#"))
	if text == "" {
		return Matches{}, ErrEmptyQuery
	}
	matches, err := s.provider.Lookup(ctx, text)
	if err != nil {
		return Matches{}, fmt.Errorf("provider lookup: %w", err)
	}
	return matches, nil
}
