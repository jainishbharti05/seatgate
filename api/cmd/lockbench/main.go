//go:build lockbench

// Command lockbench has the two steps of `make load-compare` that need the
// Redis-lock version. "prepare" removes the constraints that the version in
// SEAT_OWNER does without, and "speed" measures how fast it holds seats.
// loadtest/compare.sh runs both.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
	"uuid"

	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/lockbench"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const (
	poolSize = 20 // the booking pool of cmd/seatgate
	// Less than the 20 seconds that a hold lasts in a load test.
	duration = 10 * time.Second
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "lockbench:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	owner, err := lockbench.ParseOwner(os.Getenv("SEAT_OWNER"))
	if err != nil {
		return err
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := store.NewPool(ctx, cfg.DatabaseURL, poolSize)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch {
	case len(args) == 1 && args[0] == "prepare":
		return lockbench.Prepare(ctx, pool, owner)
	case len(args) == 2 && args[0] == "speed":
		eventID, err := uuid.Parse(args[1])
		if err != nil {
			return fmt.Errorf("event id: %w", err)
		}
		rdb, err := waitroom.Connect(cfg.RedisURL)
		if err != nil {
			return err
		}
		defer rdb.Close()
		var holds lockbench.Holder = hold.NewService(pool)
		if owner != lockbench.Postgres {
			holds = lockbench.NewHolds(pool, rdb)
		}
		speed, err := lockbench.MeasureSpeed(ctx, pool, holds, eventID, duration)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(speed)
	default:
		return errors.New("usage: lockbench prepare | lockbench speed EVENT_ID")
	}
}
