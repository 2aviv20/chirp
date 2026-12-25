package search

import (
	"context"
	"errors"
	"go/build"
	"strings"
	"testing"

	"chirp-api/internal/model"
)

type providerFunc func(context.Context, Query) (model.Page[model.Post], error)

func (f providerFunc) Search(ctx context.Context, q Query) (model.Page[model.Post], error) {
	return f(ctx, q)
}

func TestSearchPassesQueryAndReturnsPage(t *testing.T) {
	id := int64(0) // zero is a valid ID, not "unset"
	for name, query := range map[string]Query{
		"place":   {PlaceID: &id, Cursor: " opaque= "},
		"hashtag": {HashtagID: &id},
		"text":    {Text: "two words"},
	} {
		service := NewService(providerFunc(func(_ context.Context, got Query) (model.Page[model.Post], error) {
			if got != query {
				t.Errorf("%s: provider got %+v, want %+v", name, got, query)
			}
			return model.Page[model.Post]{Items: []model.Post{{ID: 7}}, NextCursor: "next"}, nil
		}))
		sent := query
		if sent.Text != "" {
			sent.Text = " \t" + sent.Text + "\n"
		}
		page, err := service.Search(context.Background(), sent)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != 7 || page.NextCursor != "next" {
			t.Errorf("%s: got %+v, %v", name, page, err)
		}
	}
}

func TestSearchNeedsExactlyOneFilter(t *testing.T) {
	service := NewService(providerFunc(func(context.Context, Query) (model.Page[model.Post], error) {
		t.Error("provider was called")
		return model.Page[model.Post]{}, nil
	}))
	id := int64(1)
	for name, query := range map[string]Query{
		"none":              {},
		"blank text":        {Text: " \t"},
		"cursor only":       {Cursor: "c"},
		"place and hashtag": {PlaceID: &id, HashtagID: &id},
		"place and text":    {PlaceID: &id, Text: "x"},
		"all":               {PlaceID: &id, HashtagID: &id, Text: "x"},
	} {
		if _, err := service.Search(context.Background(), query); !errors.Is(err, ErrInvalidFilter) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestSearchKeepsProviderErrorCause(t *testing.T) {
	service := NewService(providerFunc(func(context.Context, Query) (model.Page[model.Post], error) {
		return model.Page[model.Post]{}, ErrInvalidCursor
	}))
	if _, err := service.Search(context.Background(), Query{Text: "x"}); !errors.Is(err, ErrInvalidCursor) {
		t.Errorf("err = %v", err)
	}
}

// The business logic must not depend on a transport or a specific provider.
func TestPackageStaysIndependent(t *testing.T) {
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range pkg.Imports {
		internal := strings.HasPrefix(path, "chirp-api/") && path != "chirp-api/internal/model"
		if path == "net" || strings.HasPrefix(path, "net/") || internal {
			t.Errorf("search must not import %q", path)
		}
	}
}
