package lookup

import (
	"context"
	"errors"
	"go/build"
	"strings"
	"testing"

	"chirp-api/internal/model"
)

type providerFunc func(context.Context, string) (Matches, error)

func (f providerFunc) Lookup(ctx context.Context, text string) (Matches, error) { return f(ctx, text) }

func TestEachKindReturnsOnlyItsMatches(t *testing.T) {
	service := NewService(providerFunc(func(context.Context, string) (Matches, error) {
		return Matches{
			Places:   []model.Place{{ID: 1, Label: "Exampleville"}},
			Hashtags: []model.Hashtag{{ID: 2, Label: "#example"}},
			People:   []model.Person{{ID: 3, Label: "@example_user"}},
		}, nil
	}))
	ctx := context.Background()
	if got, err := service.Places(ctx, "ex"); err != nil || len(got) != 1 || got[0].ID != 1 {
		t.Errorf("places = %v, %v", got, err)
	}
	if got, err := service.Hashtags(ctx, "ex"); err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Errorf("hashtags = %v, %v", got, err)
	}
	if got, err := service.People(ctx, "ex"); err != nil || len(got) != 1 || got[0].ID != 3 {
		t.Errorf("people = %v, %v", got, err)
	}
}

func TestTextIsNormalised(t *testing.T) {
	for input, want := range map[string]string{
		" two words ": "two words", "#tag": "tag", " # tag": "tag", "##tag": "#tag", "a#b": "a#b", "@user": "@user",
	} {
		var got string
		service := NewService(providerFunc(func(_ context.Context, text string) (Matches, error) {
			got = text
			return Matches{}, nil
		}))
		if _, err := service.Places(context.Background(), input); err != nil || got != want {
			t.Errorf("%q: provider got %q, err %v; want %q", input, got, err, want)
		}
	}
}

func TestEmptyTextIsRejectedBeforeCallingProvider(t *testing.T) {
	service := NewService(providerFunc(func(context.Context, string) (Matches, error) {
		t.Error("provider was called")
		return Matches{}, nil
	}))
	for _, text := range []string{"", " \t", "#", " # "} {
		if _, err := service.People(context.Background(), text); !errors.Is(err, ErrEmptyQuery) {
			t.Errorf("%q: err = %v", text, err)
		}
	}
}

func TestProviderErrorKeepsCause(t *testing.T) {
	cause := errors.New("boom")
	service := NewService(providerFunc(func(context.Context, string) (Matches, error) { return Matches{}, cause }))
	if _, err := service.Hashtags(context.Background(), "x"); !errors.Is(err, cause) {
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
			t.Errorf("lookup must not import %q", path)
		}
	}
}
