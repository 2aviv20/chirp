// Package mockserver is a local HTTP server for integration tests. It serves
// synthetic JSON fixtures and simulates slow, broken and failing responses.
package mockserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"
)

const (
	defaultTimeoutHold = time.Minute
	maxRequestBody     = 1 << 20
)

// Options configures a Server.
type Options struct {
	// Fixtures is the directory of .json files to serve. Required.
	Fixtures fs.FS
	// Default applies to every request that does not override it.
	Default Scenario
	// TimeoutHold is how long ModeTimeout stays silent before dropping the
	// connection. Zero means one minute.
	TimeoutHold time.Duration
	// Logger receives one line per request. Nil disables logging.
	Logger *slog.Logger
}

// Server is an http.Handler, safe for concurrent use.
type Server struct {
	fixtures    map[string]fixture
	defaults    Scenario
	timeoutHold time.Duration
	logger      *slog.Logger
}

// New loads the fixtures and validates the options.
func New(opts Options) (*Server, error) {
	if opts.Fixtures == nil {
		return nil, errors.New("fixtures are required")
	}
	if _, err := opts.Default.resolve(); err != nil {
		return nil, fmt.Errorf("default scenario: %w", err)
	}
	if opts.TimeoutHold < 0 {
		return nil, errors.New("timeout hold must not be negative")
	}
	if opts.TimeoutHold == 0 {
		opts.TimeoutHold = defaultTimeoutHold
	}
	fixtures, err := loadFixtures(opts.Fixtures)
	if err != nil {
		return nil, err
	}
	return &Server{
		fixtures: fixtures,
		// Kept unresolved so a per-request mode still gets its own default
		// status.
		defaults:    opts.Default,
		timeoutHold: opts.TimeoutHold,
		logger:      opts.Logger,
	}, nil
}

// Listen opens a listener on the IPv4 loopback interface. The host is not
// configurable, so the server cannot be exposed to the network. Port 0 picks a
// free port.
func Listen(port int) (net.Listener, error) {
	return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.logger == nil {
		s.serve(w, r)
		return
	}
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w}
	// Deferred so that dropped connections, which panic, are logged too.
	// Headers, query strings and bodies are left out: a client under test may
	// put credentials there.
	defer func() {
		s.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status, // 0 means no response was sent
			"duration", time.Since(start))
	}()
	s.serve(rec, r)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == reservedPrefix+"health" {
		writeJSON(w, http.StatusOK, []byte(`{"status":"ok"}`))
		return
	}
	fx, ok := s.fixtures[r.URL.Path]
	if !ok {
		writeError(w, http.StatusNotFound, "fixture_not_found", "no fixture matches this path")
		return
	}
	scenario, err := s.defaults.withOverrides(r.URL.Query())
	if err == nil {
		scenario, err = scenario.resolve()
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_scenario", err.Error())
		return
	}

	var body []byte
	if fx.dynamic != nil || scenario.Delay > 0 || scenario.Mode == ModeTimeout {
		// Read before waiting, because net/http only notices a client
		// disconnect once the request body has been consumed. The content is
		// only used to match rules, never logged or stored. If reading fails,
		// what arrived is incomplete JSON, which the rules reject.
		body, _ = io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	}
	if !wait(r.Context(), scenario.Delay) {
		return
	}

	// Rules only affect the modes that send the fixture, so the simulated
	// failures work whatever the request contains.
	if fx.dynamic != nil && (scenario.Mode == ModeNormal || scenario.Mode == ModeMalformed) {
		response, err := fx.dynamic.respond(r.URL.Query(), body)
		switch {
		case errors.Is(err, errInvalidCursor):
			writeError(w, http.StatusBadRequest, "invalid_cursor", err.Error())
			return
		case err != nil:
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		fx.body, fx.malformed = response, truncate(response)
	}

	switch scenario.Mode {
	case ModeEmpty:
		w.WriteHeader(scenario.Status)
	case ModeMalformed:
		writeJSON(w, scenario.Status, fx.malformed)
	case ModeTimeout:
		wait(r.Context(), s.timeoutHold)
		// Drops the connection without sending a response.
		panic(http.ErrAbortHandler)
	case ModeError:
		writeError(w, scenario.Status, "simulated_error", "simulated server error")
	default:
		writeJSON(w, scenario.Status, fx.body)
	}
}

// wait blocks for d and reports false if ctx ended first.
func wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// allowsBody reports whether HTTP permits a body with status, which must be a
// final (non-1xx) status.
func allowsBody(status int) bool {
	return status != http.StatusNoContent && status != http.StatusNotModified
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	if !allowsBody(status) {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body) // a failed write means the client has gone
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	body, _ := json.Marshal(map[string]any{ // strings always marshal
		"error": map[string]string{"code": code, "message": message},
	})
	writeJSON(w, status, body)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets net/http reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
