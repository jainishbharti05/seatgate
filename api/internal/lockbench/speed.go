//go:build lockbench

package lockbench

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
)

const (
	// callers is how many bookings one api instance works on at once.
	callers      = 40
	seatsPerHold = 2
)

// Holder is implemented by hold.Service and Holds.
type Holder interface {
	CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h hold.Hold, replayed bool, err error)
	Release(ctx context.Context, userID, holdID uuid.UUID) error
}

// Speed is per second, for all callers together.
type Speed struct {
	Holds    float64 `json:"holds"`    // each one created and released
	Refusals float64 `json:"refusals"` // because someone else has the seats
}

// MeasureSpeed lets callers hold seats as fast as they can, for the given time.
// First each caller has seats of its own. Then someone else has them all. The
// event must have at least 80 seats, and nobody else may use it.
func MeasureSpeed(ctx context.Context, pool *pgxpool.Pool, holds Holder, eventID uuid.UUID, duration time.Duration) (Speed, error) {
	var seats []int64
	var users []uuid.UUID
	err := errors.Join(
		pool.QueryRow(ctx, `SELECT array_agg(id ORDER BY id) FROM seats WHERE event_id = $1`, eventID).Scan(&seats),
		pool.QueryRow(ctx, `
			WITH added AS (
				INSERT INTO users (email) SELECT gen_random_uuid() || '@example.com' FROM generate_series(1, $1::int) RETURNING id
			) SELECT array_agg(id) FROM added`, 2*callers).Scan(&users),
	)
	if err != nil {
		return Speed{}, fmt.Errorf("prepare: %w", err)
	}
	if len(seats) < callers*seatsPerHold {
		return Speed{}, fmt.Errorf("the event has only %d seats", len(seats))
	}
	seatsOf := func(caller int) []int64 { return seats[caller*seatsPerHold : (caller+1)*seatsPerHold] }
	create := func(ctx context.Context, user uuid.UUID, caller int) (hold.Hold, error) {
		h, _, err := holds.CreateOnce(ctx, uuid.New().String(), eventID, user, seatsOf(caller))
		return h, err
	}

	var s Speed
	s.Holds, err = perSecond(ctx, duration, func(ctx context.Context, caller int) error {
		h, err := create(ctx, users[caller], caller)
		if err != nil {
			return err
		}
		return holds.Release(ctx, users[caller], h.ID)
	})
	if err != nil {
		return Speed{}, fmt.Errorf("measure holds: %w", err)
	}

	others := users[callers:]
	taken := make([]hold.Hold, callers)
	for caller := range callers {
		if taken[caller], err = create(ctx, others[caller], caller); err != nil {
			return Speed{}, fmt.Errorf("take all seats: %w", err)
		}
	}
	s.Refusals, err = perSecond(ctx, duration, func(ctx context.Context, caller int) error {
		if _, err := create(ctx, users[caller], caller); !errors.Is(err, hold.ErrSeatsUnavailable) {
			return fmt.Errorf("a taken seat was not refused: %w", err)
		}
		return nil
	})
	if err != nil {
		return Speed{}, fmt.Errorf("measure refusals: %w", err)
	}
	for caller, h := range taken {
		if err := holds.Release(ctx, others[caller], h.ID); err != nil {
			return Speed{}, err
		}
	}
	return s, nil
}

func perSecond(ctx context.Context, duration time.Duration, work func(ctx context.Context, caller int) error) (float64, error) {
	var done atomic.Int64
	start := time.Now()
	g, ctx := errgroup.WithContext(ctx)
	for caller := range callers {
		g.Go(func() error {
			for time.Since(start) < duration {
				if err := work(ctx, caller); err != nil {
					return err
				}
				done.Add(1)
			}
			return nil
		})
	}
	err := g.Wait()
	return float64(done.Load()) / time.Since(start).Seconds(), err
}
