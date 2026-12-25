// Package upstream talks to the live service.
//
// It covers only what needs no client validation: the tester key, an optional
// proxy, opening a session, HTTP errors and rate limits. Lookups and searches
// return model.ErrUnsupported, because the service accepts them only from a
// client that has passed its device check and signs its requests. RESEARCH.md
// lists the gaps.
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"chirp-api/internal/config"
	"chirp-api/internal/lookup"
	"chirp-api/internal/model"
	"chirp-api/internal/search"
)

const (
	// BaseURL is the only host this package contacts.
	BaseURL = "https://chirp.clerix.io"

	// userAgent names this program honestly. It must not imitate a browser.
	userAgent = "chirp-api/1.0"

	sessionPath     = "/api/v1/session"
	maxResponseSize = 1 << 20
	requestTimeout  = 15 * time.Second

	// Used when a response gives no usable reset time.
	defaultPause = time.Minute
	maxPause     = time.Hour
)

// Client is safe for concurrent use.
type Client struct {
	base     string
	key      config.Secret
	proxySet bool
	secrets  []string // values to remove from error messages
	http     *http.Client
	logger   *slog.Logger
	now      func() time.Time

	mu          sync.Mutex
	pausedUntil time.Time
}

// New returns a Client. It sends nothing. The proxy is optional.
func New(key, proxy config.Secret, logger *slog.Logger) (*Client, error) {
	return newClient(BaseURL, key, proxy, logger)
}

func newClient(base string, key, proxy config.Secret, logger *slog.Logger) (*Client, error) {
	if !key.IsSet() {
		return nil, errors.New("TESTER_KEY is required for the upstream provider")
	}
	secrets := []string{key.Reveal()}
	transport := &http.Transport{TLSHandshakeTimeout: 10 * time.Second}
	if proxy.IsSet() {
		proxyURL, err := parseProxy(proxy)
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(proxyURL)
		password, _ := proxyURL.User.Password()
		secrets = append(secrets, password, proxyURL.User.Username(), proxyURL.Hostname())
	}
	return &Client{
		base:     base,
		key:      key,
		proxySet: proxy.IsSet(),
		secrets:  secrets,
		logger:   logger,
		now:      time.Now,
		http: &http.Client{
			Transport: transport,
			Timeout:   requestTimeout,
			// Following a redirect could send the key to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// parseProxy reads host:port:username:password. The error must never contain
// the value.
func parseProxy(proxy config.Secret) (*url.URL, error) {
	parts := strings.SplitN(proxy.Reveal(), ":", 4)
	if len(parts) == 4 && parts[0] != "" && parts[2] != "" && parts[3] != "" {
		if port, err := strconv.ParseUint(parts[1], 10, 16); err == nil && port > 0 {
			return &url.URL{
				Scheme: "http",
				Host:   parts[0] + ":" + parts[1],
				User:   url.UserPassword(parts[2], parts[3]),
			}, nil
		}
	}
	return nil, errors.New("CHIRP_PROXY must look like host:port:username:password")
}

// CheckAccess opens a session to confirm that the service is reachable and
// accepts the key. The session is not kept: nothing can use it yet.
func (c *Client) CheckAccess(ctx context.Context) error {
	body, err := c.do(ctx, http.MethodPost, sessionPath)
	if err != nil {
		return fmt.Errorf("open session: %w", err)
	}
	var session struct {
		Token string `json:"token"`
	}
	// The body is left out of the errors because it may hold the token.
	if json.Unmarshal(body, &session) != nil || session.Token == "" {
		return errors.New("open session: unexpected response")
	}
	return nil
}

// Lookup implements lookup.Provider.
func (c *Client) Lookup(context.Context, string) (lookup.Matches, error) {
	return lookup.Matches{}, model.ErrUnsupported
}

// Search implements search.Provider.
func (c *Client) Search(context.Context, search.Query) (model.Page[model.Post], error) {
	return model.Page[model.Post]{}, model.ErrUnsupported
}

// do sends one request and returns the body of a 2xx response. It never
// retries. While a rate limit is used up it fails without sending anything.
func (c *Client) do(ctx context.Context, method, path string) ([]byte, error) {
	if c.paused() {
		return nil, model.ErrRateLimited
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-tester", c.key.Reveal())
	start := time.Now()
	resp, err := c.http.Do(req)
	c.logRequest(method, path, resp, time.Since(start))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	c.recordLimits(resp)

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, c.responseError(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(body) > maxResponseSize {
		return nil, errors.New("response is too large")
	}
	return body, nil
}

// Headers that are safe to log. Any other header may hold a cookie or token.
var loggedHeaders = []string{
	"ratelimit-limit", "ratelimit-remaining", "ratelimit-reset", "ratelimit-scope", "retry-after",
}

// safeValue matches the short, plain values expected in loggedHeaders.
var safeValue = regexp.MustCompile(`^[A-Za-z0-9 ,:;=_-]{1,40}$`)

// logRequest records the outcome of one request. It must never log the body,
// other headers or any secret. A nil resp means that no response arrived.
func (c *Client) logRequest(method, path string, resp *http.Response, duration time.Duration) {
	attrs := []any{
		"method", method,
		"path", path,
		"duration", duration.Round(time.Millisecond),
		"tester_key_set", c.key.IsSet(),
		"proxy_set", c.proxySet,
	}
	if resp == nil {
		c.logger.Warn("upstream request got no response", attrs...)
		return
	}
	// Parsing drops parameters, so only a type such as text/html is logged.
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || len(contentType) > 60 {
		contentType = "missing or invalid"
	}
	attrs = append(attrs, "status", resp.StatusCode, "content_type", contentType)
	for _, name := range loggedHeaders {
		value := resp.Header.Get(name)
		if value == "" {
			continue
		}
		if !safeValue.MatchString(value) {
			value = "invalid"
		}
		attrs = append(attrs, name, value)
	}
	level := slog.LevelInfo
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		level = slog.LevelWarn
	}
	c.logger.Log(context.Background(), level, "upstream response", attrs...)
}

func (c *Client) paused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now().Before(c.pausedUntil)
}

// recordLimits pauses the whole client once any limit is used up. The service
// counts different kinds of request together, so pausing only one kind would
// not be safe.
func (c *Client) recordLimits(resp *http.Response) {
	remaining, err := strconv.Atoi(resp.Header.Get("ratelimit-remaining"))
	usedUp := err == nil && remaining <= 0
	if !usedUp && resp.StatusCode != http.StatusTooManyRequests {
		return
	}
	pause := defaultPause
	for _, name := range []string{"ratelimit-reset", "retry-after"} {
		if seconds, err := strconv.Atoi(resp.Header.Get(name)); err == nil && seconds > 0 {
			pause = time.Duration(min(seconds, int(maxPause/time.Second))) * time.Second
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if until := c.now().Add(pause); until.After(c.pausedUntil) {
		c.pausedUntil = until
	}
}
