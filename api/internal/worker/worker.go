// Package worker runs background jobs on a timer.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The error is only about invalid names, so it is safe to leave out.
var failures, _ = otel.Meter("github.com/jainishbharti05/seatgate/api/internal/worker").
	Int64Counter("seatgate.job.failures", metric.WithDescription("Runs of a background job that failed"))

// minRunTimeout ends a run that hangs, for example on a dead connection. Jobs
// that run rarely have more to do, so they get a tenth of their interval.
const minRunTimeout = 10 * time.Second

// Every runs job now and then once per interval, until ctx is cancelled. A run
// that fails is logged and the next one happens as usual. Runs never overlap.
func Every(ctx context.Context, logger *slog.Logger, name string, interval time.Duration, job func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// An error during shutdown only means that the run was cut short.
		if err := runOnce(ctx, max(minRunTimeout, interval/10), job); err != nil && ctx.Err() == nil {
			failures.Add(ctx, 1, metric.WithAttributes(attribute.String("job", name)))
			logger.Error("job failed", "job", name, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runOnce(ctx context.Context, timeout time.Duration, job func(context.Context) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Without this, a panic in one job would stop the whole process.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return job(ctx)
}
