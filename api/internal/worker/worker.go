// Package worker runs background jobs on a timer.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// runTimeout ends a run that hangs, for example on a dead connection.
const runTimeout = 10 * time.Second

// Every runs job now and then once per interval, until ctx is cancelled. A run
// that fails is logged and the next one happens as usual. Runs never overlap.
func Every(ctx context.Context, logger *slog.Logger, name string, interval time.Duration, job func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// An error during shutdown only means that the run was cut short.
		if err := runOnce(ctx, job); err != nil && ctx.Err() == nil {
			logger.Error("job failed", "job", name, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runOnce(ctx context.Context, job func(context.Context) error) (err error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	// Without this, a panic in one job would stop the whole process.
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return job(ctx)
}
