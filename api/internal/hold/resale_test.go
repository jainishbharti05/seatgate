package hold_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

// canceler is implemented by booking.Service and by the broken version below.
type canceler interface {
	Cancel(ctx context.Context, userID, bookingID uuid.UUID) (booking.Booking, error)
}

func newCanceler(pool *pgxpool.Pool) canceler {
	return booking.NewService(pool, ticket.NewCodes([]byte("a key that only this test uses")))
}

func TestCanceledSeatsAreSoldAgainToOnePersonAtATime(t *testing.T) {
	const wanted = 100
	pool := testdb.OwnPool(t)
	till := newTill(t, pool, 0)
	got := resell(t, pool, till, newCanceler(pool), func(r resales) bool { return r.sold >= wanted || r.clashes > 0 })
	t.Logf("canceled seats were sold again %d times, %d of them while someone else still had the seat", got.sold, got.clashes)
	require.Zero(t, got.clashes)
	require.GreaterOrEqual(t, got.sold, wanted, "too few to prove anything")
	require.Zero(t, till.wrongRefunds(t, pool), "payments that gave back something else than they should")
	testdb.RequireCleanAudits(t, pool)
}

// This tests the test above. The database has all its constraints here, and they
// can't help: the broken version frees a seat that already belongs to someone else.
func TestResellingCatchesABrokenCancellation(t *testing.T) {
	pool := testdb.OwnPool(t)
	got := resell(t, pool, newTill(t, pool, 0), brokenCanceler{pool}, func(r resales) bool { return r.clashes > 0 })
	t.Logf("broken version: caught after %d resales", got.sold)
	require.Positive(t, got.clashes, "the broken version was not caught")
}

type resales struct {
	sold    int // how often a seat was sold that had been canceled before
	clashes int // how often someone got a seat while another user still had it
}

// resell lets 60 users buy and cancel 12 seats again and again, until there is
// enough to judge or a minute is over. They cancel with two clicks. Who has
// which seat is kept here, from what the users were told, and not read from the
// database.
func resell(t *testing.T, pool *pgxpool.Pool, till *till, bookings canceler, enough func(resales) bool) resales {
	t.Helper()
	const users, seatCount = 60, 12
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, seatCount)
	holds := hold.NewService(pool)
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()

	var mu sync.Mutex
	var got resales
	owner, soldBefore := map[int64]uuid.UUID{}, map[int64]bool{}
	// update calls change for each seat, one user at a time.
	update := func(picked []int64, change func(seat int64)) {
		mu.Lock()
		defer mu.Unlock()
		for _, seat := range picked {
			change(seat)
		}
		if enough(got) {
			stop()
		}
	}

	shop := func(user uuid.UUID) error {
		n := 1 + rand.IntN(3)
		first := rand.IntN(seatCount - n + 1)
		picked := seats[first : first+n]
		h, err := holds.Create(ctx, eventID, user, picked)
		if err != nil {
			time.Sleep(rand.N(20 * time.Millisecond))
			return ignoreRefusals(err)
		}
		update(picked, func(seat int64) {
			if _, taken := owner[seat]; taken {
				got.clashes++
			}
			owner[seat] = user
		})
		result, bookingID, err := till.buy(ctx, user, h.ID, 0)
		if err != nil {
			return err
		}
		if result != confirmed {
			return errors.New("a purchase was not confirmed")
		}
		// They give the seats up before they ask, because someone else can have
		// them before the answer arrives.
		update(picked, func(seat int64) {
			if soldBefore[seat] {
				got.sold++
			}
			soldBefore[seat] = true
			if owner[seat] == user {
				delete(owner, seat)
			}
		})
		var clicks errgroup.Group
		for range 2 {
			clicks.Go(func() error { _, err := bookings.Cancel(ctx, user, bookingID); return err })
		}
		return clicks.Wait()
	}
	var g errgroup.Group
	for _, user := range testdb.NewUsers(t, pool, users) {
		g.Go(func() error {
			for ctx.Err() == nil {
				if err := shop(user); err != nil && ctx.Err() == nil {
					return err
				}
			}
			return nil
		})
	}
	require.NoError(t, g.Wait())
	return got
}

// brokenCanceler looks at the status without a lock and then frees the seats
// by their ids. When someone clicks twice, both clicks see a confirmed booking.
// The second one can take the seats away from the person who has just got them.
type brokenCanceler struct{ pool *pgxpool.Pool }

func (b brokenCanceler) Cancel(ctx context.Context, _, bookingID uuid.UUID) (booking.Booking, error) {
	var status string
	if err := b.pool.QueryRow(ctx, `SELECT status FROM bookings WHERE id = $1`, bookingID).Scan(&status); err != nil {
		return booking.Booking{}, err
	}
	if status != "confirmed" {
		return booking.Booking{}, nil
	}
	time.Sleep(rand.N(300 * time.Millisecond)) // any real work between the two
	err := pgx.BeginFunc(ctx, b.pool, func(tx pgx.Tx) error {
		for _, sql := range []string{
			`UPDATE seat_claims SET live = false WHERE live AND seat_id IN (SELECT seat_id FROM booking_seats WHERE booking_id = $1)`,
			`UPDATE booking_seats SET live = false WHERE live AND seat_id IN (SELECT seat_id FROM booking_seats WHERE booking_id = $1)`,
			`DELETE FROM tickets WHERE booking_id = $1`,
			`UPDATE bookings SET status = 'canceled', canceled_at = now() WHERE id = $1`,
			`UPDATE holds SET status = 'released' WHERE id = (SELECT hold_id FROM bookings WHERE id = $1)`,
		} {
			if _, err := tx.Exec(ctx, sql, bookingID); err != nil {
				return err
			}
		}
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "40P01" { // it has no lock order, so it can also deadlock
		return booking.Booking{}, nil
	}
	return booking.Booking{}, err
}
