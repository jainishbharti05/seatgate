//go:build lockbench

package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/lockbench"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
)

// This file is only in the build for `make load-compare`. SEAT_OWNER then picks
// the version, and one of them is the real one. See internal/lockbench.

func newSeats(ctx context.Context, bookingPool, readPool *pgxpool.Pool, rdb *redis.Client, payments *payment.Service, logger *slog.Logger) (seats, error) {
	owner, err := lockbench.ParseOwner(os.Getenv("SEAT_OWNER"))
	if err != nil {
		return seats{}, err
	}
	logger.Warn("this build is only for load tests", "seat_owner", owner)
	if owner == lockbench.Postgres {
		return seats{hold.NewService(bookingPool), payments, seatmap.NewHub(ctx, readPool, logger)}, nil
	}
	holds := lockbench.NewHolds(bookingPool, rdb)
	hub := seatmap.NewHubFrom(ctx, lockbench.NewHolds(readPool, rdb), logger)
	return seats{holds, lockbench.NewPayments(payments, holds), hub}, nil
}

func newSweeper(pool *pgxpool.Pool, rdb *redis.Client) (func(context.Context) (int64, error), error) {
	owner, err := lockbench.ParseOwner(os.Getenv("SEAT_OWNER"))
	if err != nil {
		return nil, err
	}
	if owner == lockbench.Postgres {
		return hold.NewService(pool).Sweep, nil
	}
	return lockbench.NewHolds(pool, rdb).Sweep, nil
}
