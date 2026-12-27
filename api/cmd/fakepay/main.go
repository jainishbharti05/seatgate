// Command fakepay stands in for Stripe during local development and load tests.
// See internal/fakepay for what it can do.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fakepay:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string, out io.Writer) error {
	cfg, err := load(getenv)
	if err != nil {
		return err
	}
	cfg.Logger = slog.New(slog.NewJSONHandler(out, nil))
	srv := &http.Server{
		Addr:              cmp.Or(getenv("HTTP_ADDR"), ":8090"),
		Handler:           fakepay.New(cfg),
		ReadHeaderTimeout: 5 * time.Second,
	}
	// It keeps nothing worth saving, so it stops at once.
	defer context.AfterFunc(ctx, func() { srv.Close() })()
	cfg.Logger.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// load reads the settings. Without any, fakepay is fast and reliable.
func load(getenv func(string) string) (fakepay.Config, error) {
	cfg := fakepay.Config{WebhookURL: getenv("WEBHOOK_URL"), WebhookSecret: getenv("STRIPE_WEBHOOK_SECRET")}
	var errs []error
	for name, into := range map[string]*time.Duration{"MIN_DELAY": &cfg.MinDelay, "MAX_DELAY": &cfg.MaxDelay} {
		if value := getenv(name); value != "" {
			d, err := time.ParseDuration(value)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
			}
			*into = d
		}
	}
	for name, into := range map[string]*float64{
		"DUPLICATE_RATE": &cfg.DuplicateRate, "DROP_RATE": &cfg.DropRate, "DECLINE_RATE": &cfg.DeclineRate,
	} {
		if value := getenv(name); value != "" {
			rate, err := strconv.ParseFloat(value, 64)
			if err != nil || rate < 0 || rate > 1 {
				errs = append(errs, fmt.Errorf("%s must be a number from 0 to 1", name))
			}
			*into = rate
		}
	}
	return cfg, errors.Join(errs...)
}
