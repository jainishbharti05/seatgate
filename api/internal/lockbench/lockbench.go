//go:build lockbench

// Package lockbench is the design that docs/adr/0010 compares ours with: a
// seat belongs to whoever has its lock in Redis, and the lock ends by itself.
// Everything else, such as payments, is the real code. The build tag above
// keeps this package out of the real service.
//
// Postgres still has a row for each hold, because payments need one. But it no
// longer decides who owns a seat: nothing here looks at the holds of others.
package lockbench

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Owner says what decides who owns a seat.
type Owner string

const (
	// Postgres is the real service.
	Postgres Owner = "postgres"
	// RedisChecked uses Redis locks, and booking_seats takes each seat once.
	RedisChecked Owner = "redis-checked"
	// RedisUnchecked uses only Redis locks.
	RedisUnchecked Owner = "redis-unchecked"
)

func ParseOwner(name string) (Owner, error) {
	owner := Owner(name)
	if !slices.Contains([]Owner{Postgres, RedisChecked, RedisUnchecked}, owner) {
		return "", fmt.Errorf("SEAT_OWNER is %q, and must be %s, %s or %s", name, Postgres, RedisChecked, RedisUnchecked)
	}
	return owner, nil
}

// Prepare removes the constraints that a version does without. It changes the
// schema for good, so it needs a database of its own.
func Prepare(ctx context.Context, pool *pgxpool.Pool, owner Owner) error {
	sql := ""
	if owner != Postgres {
		sql = `DROP INDEX IF EXISTS seat_claims_one_live_per_seat;`
	}
	if owner == RedisUnchecked {
		sql += `ALTER TABLE booking_seats DROP CONSTRAINT IF EXISTS booking_seats_pkey;`
	}
	if sql == "" {
		return nil
	}
	if _, err := pool.Exec(ctx, sql); err != nil {
		return fmt.Errorf("remove constraints: %w", err)
	}
	return nil
}
