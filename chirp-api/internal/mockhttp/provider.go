// Package mockhttp provides lookups and searches from the local mock server.
//
// It reads JSON, which is what the mock serves. The researched upstream sends
// Protocol Buffers and signs its requests; neither is implemented here.
package mockhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"chirp-api/internal/lookup"
	"chirp-api/internal/model"
)

const (
	lookupPath      = "/api/v1/typeahead"
	maxResponseSize = 1 << 20
)

// Provider is safe for concurrent use.
type Provider struct {
	base   *url.URL
	client *http.Client
}

// New returns a Provider for the mock server at baseURL, which must be an
// http URL on a loopback host.
func New(baseURL string) (*Provider, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("mock server URL: %w", err)
	}
	if base.Scheme != "http" || !isLoopback(base.Hostname()) {
		return nil, errors.New("mock server URL must be http on localhost or a loopback address")
	}
	return &Provider{
		base: base,
		client: &http.Client{
			// A transport of its own, so proxy settings are not used.
			Transport: &http.Transport{},
			// Following a redirect could lead away from localhost.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

type itemJSON struct {
	ID    *int64 `json:"id"`
	Label string `json:"label"`
	Type  string `json:"type"`
	Count *int64 `json:"count"`
}

// Lookup implements lookup.Provider.
func (p *Provider) Lookup(ctx context.Context, text string) (lookup.Matches, error) {
	target := p.base.JoinPath(lookupPath)
	target.RawQuery = url.Values{"q": {text}}.Encode()
	body, err := p.fetch(ctx, http.MethodGet, target, nil)
	if err != nil {
		return lookup.Matches{}, err
	}
	return parseMatches(body)
}

// statusError is a response other than 200.
type statusError struct {
	status int
	code   string // the mock's error code, or empty
}

func (e *statusError) Error() string {
	return fmt.Sprintf("mock server returned status %d (code %q)", e.status, e.code)
}

// fetch sends one request, with a JSON body if body is not nil, and returns the
// body of a 200 response.
func (p *Provider) fetch(ctx context.Context, method string, target *url.URL, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(data) > maxResponseSize {
		return nil, errors.New("response is too large")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, model.ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		var payload struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &payload) // the code is optional
		return nil, &statusError{status: resp.StatusCode, code: payload.Error.Code}
	}
	return data, nil
}

func parseMatches(body []byte) (lookup.Matches, error) {
	var payload struct {
		Items []itemJSON `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return lookup.Matches{}, fmt.Errorf("parse response: %w", err)
	}
	if payload.Items == nil {
		return lookup.Matches{}, errors.New("response has no items list")
	}
	var matches lookup.Matches
	for i, item := range payload.Items {
		if item.ID == nil || item.Label == "" {
			return lookup.Matches{}, fmt.Errorf("item %d has no id or label", i)
		}
		switch item.Type {
		case "place":
			matches.Places = append(matches.Places, model.Place{ID: *item.ID, Label: item.Label, Count: item.Count})
		case "hashtag":
			matches.Hashtags = append(matches.Hashtags, model.Hashtag{ID: *item.ID, Label: item.Label, Count: item.Count})
		case "user":
			matches.People = append(matches.People, model.Person{ID: *item.ID, Label: item.Label, Count: item.Count})
		default:
			return lookup.Matches{}, fmt.Errorf("item %d has unknown type %q", i, item.Type)
		}
	}
	return matches, nil
}
