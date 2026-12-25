package mockhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

const searchPath = "/api/v1/search/posts"

type searchRequestJSON struct {
	PlaceID   *int64 `json:"place_id,omitempty"`
	HashtagID *int64 `json:"hashtag_id,omitempty"`
	Text      string `json:"q,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type pageJSON struct {
	Items      []postJSON `json:"items"`
	NextCursor string     `json:"next_cursor"`
	Total      *int64     `json:"total"`
}

type postJSON struct {
	ID     *int64 `json:"id"`
	Text   string `json:"text"`
	Author *struct {
		ID     int64  `json:"id"`
		Handle string `json:"handle"`
	} `json:"author"`
	Place *struct {
		ID   int64   `json:"id"`
		Name string  `json:"name"`
		Lat  float64 `json:"lat"`
		Lng  float64 `json:"lng"`
	} `json:"place"`
	Hashtags    []string `json:"hashtags"`
	CreatedAt   *int64   `json:"created_at"` // Unix seconds
	Likes       int64    `json:"likes"`
	Replies     int64    `json:"replies"`
	Reposts     *int64   `json:"reposts"`
	Impressions int64    `json:"impressions"`
}

// Search implements search.Provider.
func (p *Provider) Search(ctx context.Context, query search.Query) (model.Page[model.Post], error) {
	var page model.Page[model.Post]
	request, err := json.Marshal(searchRequestJSON{
		PlaceID: query.PlaceID, HashtagID: query.HashtagID, Text: query.Text, Cursor: query.Cursor,
	})
	if err != nil {
		return page, err
	}
	body, err := p.fetch(ctx, http.MethodPost, p.base.JoinPath(searchPath), request)
	if err != nil {
		var status *statusError
		if errors.As(err, &status) && status.code == "invalid_cursor" {
			return page, search.ErrInvalidCursor
		}
		return page, err
	}
	return parsePage(body)
}

func parsePage(body []byte) (model.Page[model.Post], error) {
	var payload pageJSON
	if err := json.Unmarshal(body, &payload); err != nil {
		return model.Page[model.Post]{}, fmt.Errorf("parse response: %w", err)
	}
	if payload.Items == nil {
		return model.Page[model.Post]{}, errors.New("response has no items list")
	}
	posts := make([]model.Post, len(payload.Items))
	for i, item := range payload.Items {
		if item.ID == nil || item.Author == nil || item.CreatedAt == nil {
			return model.Page[model.Post]{}, fmt.Errorf("post %d has no id, author or created_at", i)
		}
		posts[i] = model.Post{
			ID:          *item.ID,
			Text:        item.Text,
			Author:      model.Author(*item.Author),
			Place:       (*model.PostPlace)(item.Place),
			Hashtags:    item.Hashtags,
			CreatedAt:   time.Unix(*item.CreatedAt, 0).UTC(),
			Likes:       item.Likes,
			Replies:     item.Replies,
			Reposts:     item.Reposts,
			Impressions: item.Impressions,
		}
	}
	return model.Page[model.Post]{Items: posts, NextCursor: payload.NextCursor, Total: payload.Total}, nil
}
