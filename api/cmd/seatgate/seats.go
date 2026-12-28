//go:build !lockbench

package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
)

// In the real service Postgres always decides who owns a seat. For the
// comparison with Redis locks, seats_lockbench.go takes the place of this file.

func newSeats(ctx context.Context, bookingPool, readPool *pgxpool.Pool, _ *redis.Client, payments *payment.Service, logger *slog.Logger) (seats, error) {
	return seats{hold.NewService(bookingPool), payments, seatmap.NewHub(ctx, readPool, logger)}, nil
}

// newSweeper returns the job that ends expired holds.
func newSweeper(pool *pgxpool.Pool, _ *redis.Client) (func(context.Context) (int64, error), error) {
	return hold.NewService(pool).Sweep, nil
}
