// Package model holds the data types shared by providers, services and
// transports. Every field corresponds to one named in the captured client
// schema; see RESEARCH.md.
package model

import (
	"errors"
	"time"
)

// Errors any provider can return.
var (
	// ErrRateLimited means the upstream's rate limit is used up.
	ErrRateLimited = errors.New("the upstream rate limit was reached")
	// ErrUnsupported means the provider does not implement the operation.
	ErrUnsupported = errors.New("the provider does not support this operation")
)

// Place is a place returned by a lookup.
type Place struct {
	ID    int64
	Label string
	Count *int64 // nil if absent; what it counts is unverified
}

// Hashtag is a hashtag returned by a lookup. Label includes the leading "#".
type Hashtag struct {
	ID    int64
	Label string
	Count *int64 // nil if absent; what it counts is unverified
}

// Person is a user returned by a lookup. Label includes the leading "@".
type Person struct {
	ID    int64
	Label string
	Count *int64 // nil if absent; what it counts is unverified
}

// Post is a published post.
type Post struct {
	ID          int64
	Text        string
	Author      Author
	Place       *PostPlace // nil if the post has no place
	Hashtags    []string
	CreatedAt   time.Time
	Likes       int64
	Replies     int64
	Reposts     *int64 // nil if absent
	Impressions int64
}

// Author is the author of a Post.
type Author struct {
	ID     int64
	Handle string
}

// PostPlace is the place attached to a Post. Unlike Place it has coordinates.
type PostPlace struct {
	ID   int64
	Name string
	Lat  float64
	Lng  float64
}

// Page is one page of results.
type Page[T any] struct {
	Items      []T
	NextCursor string // opaque; empty on the last page
	Total      *int64 // nil if absent
}
