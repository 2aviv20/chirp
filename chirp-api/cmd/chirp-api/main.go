// Command chirp-api serves the search API on 127.0.0.1.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"chirp-api/internal/config"
	"chirp-api/internal/httpapi"
	"chirp-api/internal/lookup"
	"chirp-api/internal/mockhttp"
	"chirp-api/internal/search"
	"chirp-api/internal/upstream"
)

type provider interface {
	lookup.Provider
	search.Provider
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "chirp-api:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	source, err := newProvider(cfg, logger)
	if err != nil {
		return err
	}
	handler := httpapi.New(search.NewService(source), lookup.NewService(source), logger)

	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Port)))
	if err != nil {
		return err
	}
	logger.Info("listening", "url", "http://"+listener.Addr().String(), "provider", cfg.Provider,
		"tester_key_set", cfg.TesterKey.IsSet(), "proxy_set", cfg.Proxy.IsSet())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// newProvider is the one place that chooses the provider.
func newProvider(cfg config.Config, logger *slog.Logger) (provider, error) {
	if cfg.Provider == config.ProviderMock {
		mock, err := mockhttp.New(cfg.MockURL)
		if err != nil {
			return nil, fmt.Errorf("CHIRP_MOCK_URL: %w", err)
		}
		return mock, nil
	}
	client, err := upstream.New(cfg.TesterKey, cfg.Proxy, logger)
	if err != nil {
		return nil, err
	}
	// Fail at startup rather than on the first request.
	if err := client.CheckAccess(context.Background()); err != nil {
		return nil, fmt.Errorf("upstream: %w", err)
	}
	return client, nil
}
