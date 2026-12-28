package hold_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

const perUser = 10 // the default of events.max_seats_per_user

func TestAUserGetsTenSeatsPerEvent(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 13)
	user := newUser(t, pool)
	testdb.SellSeats(t, pool, eventID, user, seats[:6])

	_, err := holds.Create(t.Context(), eventID, user, seats[6:11])
	require.ErrorIs(t, err, hold.ErrSeatLimit)
	var limit *hold.LimitError
	require.ErrorAs(t, err, &limit)
	require.Equal(t, hold.LimitError{Limit: perUser, Booked: 6}, *limit)

	h, err := holds.Create(t.Context(), eventID, user, seats[6:10])
	require.NoError(t, err, "the refused request must leave nothing behind, and exactly ten are allowed")
	require.NoError(t, holds.Release(t.Context(), user, h.ID))
	testdb.SellSeats(t, pool, eventID, user, seats[6:10])
	_, err = holds.Create(t.Context(), eventID, user, seats[10:11])
	require.ErrorIs(t, err, hold.ErrSeatLimit)

	// Other people and other events have their own ten.
	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats[10:11])
	require.NoError(t, err)
	otherEvent, otherSeats := newEvent(t, pool, 300, 6)
	_, err = holds.Create(t.Context(), otherEvent, user, otherSeats)
	require.NoError(t, err)
}

func TestSeatsThatWereNotPaidDoNotCount(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 6)
	user := newUser(t, pool)
	for range 3 { // 18 seats held, none of them kept
		h, err := holds.Create(t.Context(), eventID, user, seats)
		require.NoError(t, err)
		require.NoError(t, holds.Release(t.Context(), user, h.ID))
	}
}

// Someone has 6 seats that are being paid, and asks for 6 more in many tabs at
// the moment when the payment goes through. Before that they still have an open
// hold, and after that they are over the limit. There must be nothing between.
func TestNobodyGetsPastTheLimitWhileAPaymentGoesThrough(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	const rounds = 30
	overLimit := 0
	for range rounds {
		won, refused := raceAPayment(t, pool, holds.Create)
		require.Zero(t, won, "someone got more than ten seats")
		overLimit += refused
	}
	require.Positive(t, overLimit, "no request came after the payment, so the limit was not tested")
	t.Logf("%d rounds, %d requests refused by the limit, none got through", rounds, overLimit)
}

// The same race against a version that counts first and inserts the hold later.
func TestThePaymentRaceCatchesABrokenVersion(t *testing.T) {
	pool := testdb.Pool(t)
	won, _ := raceAPayment(t, pool, func(ctx context.Context, eventID, userID uuid.UUID, seatIDs []int64) (hold.Hold, error) {
		return hold.Hold{}, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			booked, err := q.CountBookedSeats(ctx, store.CountBookedSeatsParams{UserID: userID, EventID: eventID})
			if err != nil {
				return err
			}
			if int(booked)+len(seatIDs) > perUser {
				return hold.ErrSeatLimit
			}
			time.Sleep(50 * time.Millisecond) // long enough for the payment to finish
			created, err := q.InsertHold(ctx, store.InsertHoldParams{
				EventID: eventID, UserID: userID, TotalCents: 1, HoldSeconds: 300,
			})
			if err != nil {
				return err
			}
			if len(created) == 0 {
				return hold.ErrHoldExists
			}
			_, err = q.InsertSeatClaims(ctx, store.InsertSeatClaimsParams{HoldID: created[0].ID, SeatIds: seatIDs})
			return err
		})
	})
	require.Positive(t, won, "the broken version was not caught")
}

type createHold func(ctx context.Context, eventID, userID uuid.UUID, seatIDs []int64) (hold.Hold, error)

// raceAPayment returns how many of the requests got seats, and how many were
// refused because of the limit.
func raceAPayment(t *testing.T, pool *pgxpool.Pool, create createHold) (won, overLimit int) {
	t.Helper()
	const tabs = 12
	eventID, seats := newEvent(t, pool, 300, 12)
	user := newUser(t, pool)
	paid, err := hold.NewService(pool).Create(t.Context(), eventID, user, seats[:6])
	require.NoError(t, err)
	testdb.Exec(t, pool, `UPDATE holds SET status = 'paying' WHERE id = $1`, paid.ID)

	results := make(chan error)
	done := make(chan struct{})
	var g errgroup.Group
	for range tabs {
		g.Go(func() error {
			for last := false; ; {
				select {
				case <-done:
					last = true // one more, which starts after the payment
				default:
				}
				_, err := create(t.Context(), eventID, user, seats[6:])
				results <- err
				if last || err == nil {
					return nil
				}
			}
		})
	}
	g.Go(func() error {
		defer close(done)
		time.Sleep(10 * time.Millisecond)
		// What payment.Service does when it hears that the card was accepted.
		return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			bookingID, err := q.BookHold(t.Context(), paid.ID)
			if err != nil {
				return err
			}
			if _, err := q.InsertBookingSeats(t.Context(), store.InsertBookingSeatsParams{BookingID: bookingID, HoldID: paid.ID}); err != nil {
				return err
			}
			time.Sleep(5 * time.Millisecond) // so that requests arrive before the commit
			return nil
		})
	})
	finished := make(chan error, 1)
	go func() { finished <- g.Wait(); close(results) }()

	for err := range results {
		switch {
		case err == nil:
			won++
		case errors.Is(err, hold.ErrSeatLimit):
			overLimit++
		default:
			require.NoError(t, ignoreRefusals(err))
		}
	}
	require.NoError(t, <-finished)
	return won, overLimit
}

// The whole way, with real payments: one person buys in 20 tabs as fast as they
// can and ends up with exactly ten seats.
func TestOneUserBuysInManyTabsAndStopsAtTheLimit(t *testing.T) {
	const tabs, seatsPerTab = 20, 6
	pool := testdb.OwnPool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, tabs*seatsPerTab)
	user := newUser(t, pool)
	till := newTill(t, pool, 0)

	giveUp := time.Now().Add(time.Minute)
	var g errgroup.Group
	for tab := range tabs {
		g.Go(func() error {
			free := seats[tab*seatsPerTab : (tab+1)*seatsPerTab]
			for len(free) > 0 && time.Now().Before(giveUp) {
				n := 1 + rand.IntN(len(free))
				h, err := holds.Create(t.Context(), eventID, user, free[:n])
				var limit *hold.LimitError
				switch {
				case errors.As(err, &limit) && limit.Booked == limit.Limit:
					return nil
				case errors.As(err, &limit), errors.Is(err, hold.ErrHoldExists):
					time.Sleep(rand.N(5 * time.Millisecond))
					continue
				case err != nil:
					return err
				}
				result, _, err := till.buy(t.Context(), user, h.ID, 0)
				if err != nil {
					return err
				}
				if result == confirmed {
					free = free[n:]
				}
			}
			return nil
		})
	}
	require.NoError(t, g.Wait())
	require.EqualValues(t, perUser, testdb.QueryOne[int](t, pool, `
		SELECT count(*) FROM booking_seats bs JOIN bookings b ON b.id = bs.booking_id WHERE b.user_id = $1`, user))
	testdb.RequireCleanAudits(t, pool)
}
