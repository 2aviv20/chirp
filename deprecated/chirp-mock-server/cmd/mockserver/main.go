// Command mockserver serves synthetic JSON fixtures on 127.0.0.1.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mockserver"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mockserver:", err)
		os.Exit(1)
	}
}

func run() error {
	port := flag.Int("port", 8081, "port on 127.0.0.1 (0 picks a free port)")
	fixtures := flag.String("fixtures", "testdata", "directory of JSON fixtures")
	mode := flag.String("mode", "normal", "default mode: normal, empty, malformed, timeout or error")
	status := flag.Int("status", 0, "default HTTP status (0 means 500 in error mode, otherwise 200)")
	delay := flag.Duration("delay", 0, "default response delay, such as 250ms")
	hold := flag.Duration("timeout-hold", time.Minute, "how long timeout mode waits before dropping the connection")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	handler, err := mockserver.New(mockserver.Options{
		Fixtures:    os.DirFS(*fixtures),
		Default:     mockserver.Scenario{Mode: mockserver.Mode(*mode), Status: *status, Delay: *delay},
		TimeoutHold: *hold,
		Logger:      logger,
	})
	if err != nil {
		return err
	}
	listener, err := mockserver.Listen(*port)
	if err != nil {
		return err
	}
	logger.Info("listening", "url", "http://"+listener.Addr().String())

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
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err = server.Shutdown(shutdownCtx)
	if errors.Is(err, context.DeadlineExceeded) {
		// Simulated timeouts can outlast the grace period.
		return server.Close()
	}
	return err
}
