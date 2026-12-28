package booking_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

var codes = ticket.NewCodes([]byte("a key that only this test uses"))

// sale is a confirmed booking of two seats.
type sale struct {
	eventID, user, id uuid.UUID
	seats, tickets    []int64
}

func sell(t *testing.T, pool *pgxpool.Pool) sale {
	t.Helper()
	s := sale{user: testdb.NewUsers(t, pool, 1)[0]}
	s.eventID, s.seats = testdb.NewEvent(t, pool, 300, 600, 2)
	s.tickets = testdb.SellSeats(t, pool, s.eventID, s.user, s.seats)
	s.id = testdb.QueryOne[uuid.UUID](t, pool, `SELECT id FROM bookings WHERE event_id = $1`, s.eventID)
	return s
}

// addPayment gives the booking a payment as it is after the capture.
func (s sale) addPayment(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	testdb.Exec(t, pool, `
		INSERT INTO payments (hold_id, amount_cents, currency, status, provider_ref, next_attempt_at)
		SELECT hold_id, total_cents, 'usd', 'captured', 'pi_' || hold_id, now() - interval '1 hour' FROM bookings WHERE id = $1`, s.id)
}

func (s sale) paymentStatus(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	return testdb.QueryOne[string](t, pool, `
		SELECT p.status FROM payments p JOIN bookings b ON b.hold_id = p.hold_id WHERE b.id = $1`, s.id)
}

// requireUntouched checks that a refusal has changed nothing.
func (s sale) requireUntouched(t *testing.T, pool *pgxpool.Pool, status string) {
	t.Helper()
	require.Equal(t, status, testdb.QueryOne[string](t, pool, `SELECT status FROM bookings WHERE id = $1`, s.id))
	require.Equal(t, 2, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM tickets WHERE booking_id = $1`, s.id))
	require.Equal(t, "captured", s.paymentStatus(t, pool))
	_, err := hold.NewService(pool).Create(t.Context(), s.eventID, testdb.NewUsers(t, pool, 1)[0], s.seats)
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
}

func TestCancelingFreesTheSeatsAndAsksForTheRefund(t *testing.T) {
	pool := testdb.OwnPool(t)
	bookings := booking.NewService(pool, codes)
	s := sell(t, pool)
	s.addPayment(t, pool)

	b, err := bookings.Cancel(t.Context(), s.user, s.id)
	require.NoError(t, err)
	require.Equal(t, "canceled", b.Status)
	require.Equal(t, "pending", b.Refund)
	require.WithinDuration(t, time.Now(), *b.CanceledAt, time.Minute)
	require.Len(t, b.Seats, 2, "it still says which seats they were")
	require.Nil(t, b.Seats[0].Ticket)
	require.Equal(t, "refund_pending", s.paymentStatus(t, pool))
	require.True(t, testdb.QueryOne[bool](t, pool, `SELECT next_attempt_at <= now() FROM payments`), "the refund is due at once")
	testdb.RequireCleanAudits(t, pool)

	answer, err := gate.NewService(pool, codes).Scan(t.Context(), s.eventID, uuid.New(), codes.Code(s.tickets[0]))
	require.NoError(t, err)
	require.Equal(t, gate.NotValid, answer.Result)

	// Someone else buys the same seats. Both bookings stay in the database.
	next := testdb.NewUsers(t, pool, 1)[0]
	_, err = hold.NewService(pool).Create(t.Context(), s.eventID, next, s.seats[:1])
	require.NoError(t, err)
	testdb.SellSeats(t, pool, s.eventID, next, s.seats[1:])
	require.Equal(t, 3, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM booking_seats`))
	testdb.RequireCleanAudits(t, pool)
}

func TestCancelingAgainChangesNothing(t *testing.T) {
	pool := testdb.OwnPool(t)
	bookings := booking.NewService(pool, codes)
	s := sell(t, pool)
	s.addPayment(t, pool)
	first, err := bookings.Cancel(t.Context(), s.user, s.id)
	require.NoError(t, err)

	// The answer got lost. Meanwhile the refund was paid, someone else has the
	// seats, and the time to cancel is over.
	testdb.Exec(t, pool, `UPDATE payments SET status = 'refunded'`)
	next := testdb.NewUsers(t, pool, 1)[0]
	testdb.SellSeats(t, pool, s.eventID, next, s.seats)
	testdb.Exec(t, pool, `UPDATE events SET starts_at = now() + interval '1 hour'`)

	again, err := bookings.Cancel(t.Context(), s.user, s.id)
	require.NoError(t, err)
	require.Equal(t, first.CanceledAt, again.CanceledAt)
	require.Equal(t, "done", again.Refund)
	require.Equal(t, "refunded", s.paymentStatus(t, pool))
	require.Equal(t, 2, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM seat_claims WHERE live`), "the next buyer keeps the seats")
	testdb.RequireCleanAudits(t, pool)
}

// The sample data has such bookings.
func TestABookingWithoutAPaymentCanBeCanceled(t *testing.T) {
	pool := testdb.OwnPool(t)
	s := sell(t, pool)
	b, err := booking.NewService(pool, codes).Cancel(t.Context(), s.user, s.id)
	require.NoError(t, err)
	require.Equal(t, "canceled", b.Status)
	require.Empty(t, b.Refund, "there is nothing to give back")
	testdb.RequireCleanAudits(t, pool)
}

func TestCancelRefusals(t *testing.T) {
	pool := testdb.Pool(t)
	bookings := booking.NewService(pool, codes)
	for name, c := range map[string]struct {
		change string // SQL that gets the id of the booking
		status string
		want   error
	}{
		"a minute too late": {
			`UPDATE events SET starts_at = now() + interval '23 hours 59 minutes' WHERE id = (SELECT event_id FROM bookings WHERE id = $1)`,
			"confirmed", booking.ErrTooLate,
		},
		"one of two tickets was scanned": {
			`UPDATE tickets SET used_at = now(), scan_id = gen_random_uuid() WHERE id = (SELECT min(id) FROM tickets WHERE booking_id = $1)`,
			"confirmed", booking.ErrTicketUsed,
		},
		"the money isn't taken yet": {
			`UPDATE bookings SET status = 'pending_capture' WHERE id = $1`,
			"pending_capture", booking.ErrNotPaid,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := sell(t, pool)
			s.addPayment(t, pool)
			testdb.Exec(t, pool, c.change, s.id)
			_, err := bookings.Cancel(t.Context(), s.user, s.id)
			require.ErrorIs(t, err, c.want)
			s.requireUntouched(t, pool, c.status)
		})
	}
	t.Run("it belongs to someone else", func(t *testing.T) {
		s := sell(t, pool)
		s.addPayment(t, pool)
		_, err := bookings.Cancel(t.Context(), testdb.NewUsers(t, pool, 1)[0], s.id)
		require.ErrorIs(t, err, booking.ErrNotFound)
		s.requireUntouched(t, pool, "confirmed")
	})
	t.Run("a minute before it is too late", func(t *testing.T) {
		s := sell(t, pool)
		testdb.Exec(t, pool, `UPDATE events SET starts_at = now() + interval '24 hours 1 minute' WHERE id = $1`, s.eventID)
		_, err := bookings.Cancel(t.Context(), s.user, s.id)
		require.NoError(t, err)
	})
}

type cancelFunc func(ctx context.Context, userID, bookingID uuid.UUID) (booking.Booking, error)

// raceWithTheGate cancels a booking while several gates scan each of its
// tickets. It returns whether it was canceled and how many people got in.
func raceWithTheGate(t *testing.T, pool *pgxpool.Pool, s sale, cancel cancelFunc) (canceled bool, letIn int64) {
	t.Helper()
	openAllConnections(t, pool)
	gates := gate.NewService(pool, codes)
	var admitted atomic.Int64
	var g errgroup.Group
	start := make(chan struct{})
	for range 5 {
		for _, id := range s.tickets {
			g.Go(func() error {
				<-start
				// Canceling takes longer than a scan, so it needs a small lead
				// to come first sometimes.
				time.Sleep(rand.N(15 * time.Millisecond))
				answer, err := gates.Scan(t.Context(), s.eventID, uuid.New(), codes.Code(id))
				if answer.Result == gate.Admitted {
					admitted.Add(1)
				}
				return err
			})
		}
	}
	g.Go(func() error {
		<-start
		_, err := cancel(t.Context(), s.user, s.id)
		if errors.Is(err, booking.ErrTicketUsed) {
			return nil
		}
		canceled = err == nil
		return err
	})
	close(start)
	require.NoError(t, g.Wait())
	return canceled, admitted.Load()
}

// Nobody gets in and also gets the money back.
func TestCancelingAndScanningAtTheSameMoment(t *testing.T) {
	const rounds = 150
	pool := testdb.OwnPool(t)
	cancel := booking.NewService(pool, codes).Cancel
	wins := 0
	for range rounds {
		s := sell(t, pool)
		canceled, letIn := raceWithTheGate(t, pool, s, cancel)
		if canceled {
			wins++
			require.Zero(t, letIn, "someone got in with a canceled booking")
		} else {
			require.EqualValues(t, 2, letIn)
		}
	}
	testdb.RequireCleanAudits(t, pool)
	require.Positive(t, wins, "the gate always came first, so there was no race")
	require.Less(t, wins, rounds, "the cancellation always came first, so there was no race")
	t.Logf("the cancellation came first in %d of %d rounds", wins, rounds)
}

// This tests the test above. A version that locks the booking, looks at the
// tickets and then changes only the booking must let people in.
func TestTheRaceWithTheGateCatchesABrokenVersion(t *testing.T) {
	pool := testdb.OwnPool(t)
	broken := func(ctx context.Context, _, id uuid.UUID) (booking.Booking, error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			return booking.Booking{}, err
		}
		defer tx.Rollback(context.WithoutCancel(ctx))
		var used bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM tickets WHERE booking_id = b.id AND used_at IS NOT NULL) FROM bookings b WHERE id = $1 FOR UPDATE`, id).Scan(&used)
		if err != nil {
			return booking.Booking{}, err
		}
		if used {
			return booking.Booking{}, booking.ErrTicketUsed
		}
		time.Sleep(20 * time.Millisecond) // any real work between the two
		if _, err := tx.Exec(ctx, `UPDATE bookings SET status = 'canceled', canceled_at = now() WHERE id = $1`, id); err != nil {
			return booking.Booking{}, err
		}
		return booking.Booking{}, tx.Commit(ctx)
	}
	for range 50 {
		if canceled, letIn := raceWithTheGate(t, pool, sell(t, pool), broken); canceled && letIn > 0 {
			t.Logf("broken version: canceled, and %d people got in", letIn)
			return
		}
	}
	require.Fail(t, "the broken version was not caught")
}

// openAllConnections fills the pool, because without open connections the first
// request could be done before the second one has begun.
func openAllConnections(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var g errgroup.Group
	var all sync.WaitGroup
	all.Add(int(pool.Config().MaxConns))
	for range pool.Config().MaxConns {
		g.Go(func() error {
			conn, err := pool.Acquire(t.Context())
			all.Done()
			if err != nil {
				return err
			}
			all.Wait()
			conn.Release()
			return nil
		})
	}
	require.NoError(t, g.Wait())
}
