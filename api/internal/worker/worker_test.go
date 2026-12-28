package worker_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"

	"github.com/jainishbharti05/seatgate/api/internal/testotel"
	"github.com/jainishbharti05/seatgate/api/internal/worker"
)

// synctest runs a test with a fake clock that jumps ahead when every goroutine
// is waiting, so these take no real time.

func TestEveryRunsAtOnceAndThenOnTheInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3500*time.Millisecond)
		defer cancel()
		start := time.Now()
		var runs []time.Duration
		worker.Every(ctx, slog.New(slog.DiscardHandler), "job", time.Second, func(context.Context) error {
			runs = append(runs, time.Since(start))
			return nil
		})
		require.Equal(t, []time.Duration{0, time.Second, 2 * time.Second, 3 * time.Second}, runs)
	})
}

func TestEveryKeepsGoingAfterAFailure(t *testing.T) {
	failures := map[string]func(context.Context) error{
		"error": func(context.Context) error { return errors.New("no database") },
		"panic": func(context.Context) error { panic("no database") },
		"hang":  func(ctx context.Context) error { <-ctx.Done(); return errors.New("no database") },
	}
	for name, fail := range failures {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				var logs bytes.Buffer
				runs := 0
				worker.Every(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), "sweep", time.Second, func(ctx context.Context) error {
					runs++
					if runs == 1 {
						return fail(ctx)
					}
					cancel()
					return nil
				})
				require.Equal(t, 2, runs)
				require.Contains(t, logs.String(), "no database")
				require.Contains(t, logs.String(), "sweep")
			})
		})
	}
}

func TestEveryDoesNotReportItsOwnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var logs bytes.Buffer
		worker.Every(ctx, slog.New(slog.NewJSONHandler(&logs, nil)), "sweep", time.Second, func(ctx context.Context) error {
			cancel()
			return ctx.Err()
		})
		require.Empty(t, logs.String())
	})
}

func TestFailedRunsAreCounted(t *testing.T) {
	testotel.Start()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
		defer cancel()
		worker.Every(ctx, slog.New(slog.DiscardHandler), "count me", time.Second, func(context.Context) error {
			return errors.New("no database")
		})
	})
	failures, _ := testotel.Value(t, "seatgate.job.failures", attribute.String("job", "count me"))
	require.EqualValues(t, 3, failures)
}
