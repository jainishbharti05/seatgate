// Command seatgate is the whole backend. The first argument picks what this
// process does: "api" serves HTTP, "worker" runs background jobs, and "migrate"
// updates the database schema.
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
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/worker"
)

const (
	// docs/ARCHITECTURE.md lists the pools.
	bookingPoolSize = 20
	readPoolSize    = 4 // more made holds slower, see docs/LOAD_TESTS.md
	workerPoolSize  = 8

	shutdownTimeout = 10 * time.Second
	sweepInterval   = time.Second
	cleanupInterval = time.Hour
	auditInterval   = time.Hour
	paymentInterval = 250 * time.Millisecond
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
	if len(args) != 1 || !slices.Contains([]string{"api", "worker", "migrate"}, args[0]) {
		return errors.New("usage: seatgate api|worker|migrate")
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: cfg.LogLevel}))

	switch args[0] {
	case "migrate":
		return store.Migrate(ctx, cfg.DatabaseURL, logger)
	case "worker":
		return runWorker(ctx, cfg, logger)
	default:
		return runAPI(ctx, cfg, logger)
	}
}

// runWorker runs the background jobs until ctx is cancelled. Several workers
// can run at the same time.
func runWorker(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if cfg.StripeSecretKey == "" {
		return errors.New("STRIPE_SECRET_KEY is required")
	}
	pool, err := store.NewPool(ctx, cfg.DatabaseURL, workerPoolSize)
	if err != nil {
		return err
	}
	defer pool.Close()
	holds := hold.NewService(pool)
	payments := payment.NewService(pool, payment.NewStripe(cfg.StripeSecretKey, cfg.StripeAPIBase), logger)

	logger.Info("worker started")
	var jobs sync.WaitGroup
	jobs.Go(func() {
		worker.Every(ctx, logger, "sweep expired holds", sweepInterval, func(ctx context.Context) error {
			swept, err := holds.Sweep(ctx)
			if swept > 0 {
				logger.Info("expired holds", "count", swept)
			}
			return err
		})
	})
	jobs.Go(func() {
		worker.Every(ctx, logger, "delete old idempotency keys", cleanupInterval, func(ctx context.Context) error {
			deleted, err := idempotency.DeleteOld(ctx, pool)
			if deleted > 0 {
				logger.Info("deleted old idempotency keys", "count", deleted)
			}
			return err
		})
	})
	// Two loops, so a slow answer from Stripe doesn't hold up webhooks.
	jobs.Go(func() { worker.Every(ctx, logger, "process webhooks", paymentInterval, payments.ProcessWebhooks) })
	jobs.Go(func() { worker.Every(ctx, logger, "finish payments", paymentInterval, payments.Work) })
	jobs.Go(func() {
		worker.Every(ctx, logger, "audit", auditInterval, func(ctx context.Context) error {
			problems, err := payments.Audit(ctx)
			if err == nil {
				logger.Info("audit finished", "problems", problems)
			}
			return err
		})
	})
	jobs.Wait()
	logger.Info("worker stopped")
	return nil
}

func runAPI(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	var missing []error
	if len(cfg.SessionKey) == 0 {
		missing = append(missing, errors.New("SESSION_KEY is required"))
	}
	if cfg.StripeSecretKey == "" {
		missing = append(missing, errors.New("STRIPE_SECRET_KEY is required"))
	}
	if cfg.StripeWebhookSecret == "" {
		missing = append(missing, errors.New("STRIPE_WEBHOOK_SECRET is required"))
	}
	if len(missing) > 0 {
		return errors.Join(missing...)
	}
	// Separate pools, so people looking at the seat map can't use up the
	// connections that bookings need.
	bookingPool, err := store.NewPool(ctx, cfg.DatabaseURL, bookingPoolSize)
	if err != nil {
		return err
	}
	defer bookingPool.Close()
	readPool, err := store.NewPool(ctx, cfg.DatabaseURL, readPoolSize)
	if err != nil {
		return err
	}
	defer readPool.Close()

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}
	return serve(ctx, logger, ln, httpapi.New(httpapi.Deps{
		Logger:        logger,
		Events:        event.NewService(readPool),
		Holds:         hold.NewService(bookingPool),
		Payments:      payment.NewService(bookingPool, payment.NewStripe(cfg.StripeSecretKey, cfg.StripeAPIBase), logger),
		Webhooks:      payment.NewInbox(readPool, cfg.StripeWebhookSecret),
		Auth:          auth.NewService(readPool, cfg.SessionKey),
		SecureCookies: cfg.SecureCookies,
	}))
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
