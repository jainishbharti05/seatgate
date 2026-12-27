// Command seatgate is the whole backend. The first argument picks what this
// process does: "api" serves HTTP, "migrate" updates the database schema.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	readPoolSize    = 8 // docs/ARCHITECTURE.md lists the pools
	shutdownTimeout = 10 * time.Second
)

// main only connects run to the real process. run returns errors instead of
// exiting, so deferred cleanup happens and tests can call it.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "seatgate:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "api" && args[0] != "migrate") {
		return errors.New("usage: seatgate api|migrate")
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: cfg.LogLevel}))

	if args[0] == "migrate" {
		return store.Migrate(ctx, cfg.DatabaseURL, logger)
	}
	return runAPI(ctx, cfg, logger)
}

func runAPI(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	readPool, err := store.NewPool(ctx, cfg.DatabaseURL, readPoolSize)
	if err != nil {
		return err
	}
	defer readPool.Close()

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	return serve(ctx, logger, ln, httpapi.New(logger, event.NewService(readPool)))
}

// serve answers requests until ctx is cancelled, then stops accepting new
// connections and gives running requests a moment to finish.
func serve(ctx context.Context, logger *slog.Logger, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, // closes clients that send headers very slowly
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	// Serve blocks, so it runs in its own goroutine and reports over a channel.
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	logger.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// ctx is already cancelled, so the grace period needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
