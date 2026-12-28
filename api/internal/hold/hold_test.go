package hold_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func TestCreateHoldsTheSeatsUntilTheTimerEnds(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 3)

	h, err := hold.NewService(pool).Create(t.Context(), eventID, newUser(t, pool), []int64{seats[2], seats[0]})
	require.NoError(t, err)
	require.Equal(t, eventID, h.EventID)
	require.Equal(t, "active", h.Status)
	require.Equal(t, []int64{seats[0], seats[2]}, h.SeatIDs)
	require.EqualValues(t, 2*seatPrice, h.TotalCents)
	require.WithinDuration(t, time.Now().Add(300*time.Second), h.ExpiresAt, 10*time.Second)
	requireStatus(t, pool, h.ID, "active")
}

func TestCreateIsAllOrNothing(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 2)
	_, err := holds.Create(t.Context(), eventID, newUser(t, pool), seats[:1])
	require.NoError(t, err)

	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)

	// The second seat was not kept by the failed request.
	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats[1:])
	require.NoError(t, err)
}

func TestCreateRefusesBadRequests(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 7)
	_, otherEventSeats := newEvent(t, pool, 300, 1)

	cases := map[string]struct {
		eventID uuid.UUID
		seatIDs []int64
		want    error
	}{
		"no seats":              {eventID, nil, hold.ErrInvalidSeats},
		"same seat twice":       {eventID, []int64{seats[0], seats[0]}, hold.ErrInvalidSeats},
		"over the event limit":  {eventID, seats, hold.ErrTooManySeats},
		"seat of another event": {eventID, []int64{seats[0], otherEventSeats[0]}, hold.ErrUnknownSeat},
		"unknown event":         {uuid.New(), seats[:1], hold.ErrEventNotFound},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := holds.Create(t.Context(), c.eventID, newUser(t, pool), c.seatIDs)
			require.ErrorIs(t, err, c.want)
		})
	}
}

func TestAUserHasOneOpenHoldPerEvent(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 2)
	otherEventID, otherSeats := newEvent(t, pool, 300, 1)
	user := newUser(t, pool)
	first, err := holds.Create(t.Context(), eventID, user, seats[:1])
	require.NoError(t, err)

	_, err = holds.Create(t.Context(), eventID, user, seats[1:])
	require.ErrorIs(t, err, hold.ErrHoldExists)
	_, err = holds.Create(t.Context(), otherEventID, user, otherSeats)
	require.NoError(t, err)

	// The user's own expired hold is not in the way.
	expire(t, pool, first.ID)
	_, err = holds.Create(t.Context(), eventID, user, seats[1:])
	require.NoError(t, err)
	requireStatus(t, pool, first.ID, "expired")
}

func TestReleaseFreesTheSeats(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 1)
	user := newUser(t, pool)
	h, err := holds.Create(t.Context(), eventID, user, seats)
	require.NoError(t, err)

	require.ErrorIs(t, holds.Release(t.Context(), newUser(t, pool), h.ID), hold.ErrNotFound, "someone else's hold")
	requireStatus(t, pool, h.ID, "active")

	require.NoError(t, holds.Release(t.Context(), user, h.ID))
	requireStatus(t, pool, h.ID, "released")
	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.NoError(t, err)

	require.NoError(t, holds.Release(t.Context(), user, h.ID), "releasing again is not an error")
	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable, "releasing again must not free the new owner's seat")
}

func TestABookedHoldStaysBooked(t *testing.T) {
	pool := testdb.OwnPool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 1)
	user := newUser(t, pool)
	h, err := holds.Create(t.Context(), eventID, user, seats)
	require.NoError(t, err)
	result, _, err := newTill(t, pool, 0).buy(t.Context(), user, h.ID, 0)
	require.NoError(t, err)
	require.Equal(t, confirmed, result)
	expire(t, pool, h.ID)

	require.ErrorIs(t, holds.Release(t.Context(), user, h.ID), hold.ErrAlreadyBooked)
	swept, err := holds.Sweep(t.Context())
	require.NoError(t, err)
	require.Zero(t, swept)
	_, err = holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
}

// A hold can end in three ways, and each has its own SQL. All of them must
// free the seat and tell the payment worker to cancel an unfinished payment.
func TestEveryWayAHoldEndsFreesTheSeatAndCancelsThePayment(t *testing.T) {
	ways := map[string]struct {
		status string
		end    func(t *testing.T, pool *pgxpool.Pool, holds *hold.Service, h hold.Hold, user uuid.UUID)
	}{
		"released by the user": {"released", func(t *testing.T, _ *pgxpool.Pool, holds *hold.Service, h hold.Hold, user uuid.UUID) {
			require.NoError(t, holds.Release(t.Context(), user, h.ID))
		}},
		"expired by the sweeper": {"expired", func(t *testing.T, pool *pgxpool.Pool, holds *hold.Service, h hold.Hold, _ uuid.UUID) {
			expire(t, pool, h.ID)
			swept, err := holds.Sweep(t.Context())
			require.NoError(t, err)
			require.EqualValues(t, 1, swept)
		}},
		"expired by the next buyer": {"expired", func(t *testing.T, pool *pgxpool.Pool, holds *hold.Service, h hold.Hold, _ uuid.UUID) {
			expire(t, pool, h.ID)
			_, err := holds.Create(t.Context(), h.EventID, newUser(t, pool), h.SeatIDs)
			require.NoError(t, err)
		}},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			pool := testdb.OwnPool(t)
			holds := hold.NewService(pool)
			eventID, seats := newEvent(t, pool, 300, 2)
			user := newUser(t, pool)
			h, err := holds.Create(t.Context(), eventID, user, seats)
			require.NoError(t, err)
			testdb.Exec(t, pool, `UPDATE holds SET status = 'paying' WHERE id = $1`, h.ID)
			testdb.Exec(t, pool, `INSERT INTO payments (hold_id, amount_cents, currency, status)
				VALUES ($1, $2, 'usd', 'requires_payment')`, h.ID, h.TotalCents)

			way.end(t, pool, holds, h, user)

			requireStatus(t, pool, h.ID, way.status)
			require.Zero(t, testdb.QueryOne[int](t, pool,
				`SELECT count(*) FROM seat_claims WHERE hold_id = $1 AND live`, h.ID))
			require.Equal(t, "cancel_pending", testdb.QueryOne[string](t, pool,
				`SELECT status FROM payments WHERE hold_id = $1`, h.ID))
			testdb.RequireCleanAudits(t, pool)
		})
	}
}

func TestSweepClearsABacklogAndKeepsLiveHolds(t *testing.T) {
	pool := testdb.OwnPool(t)
	holds := hold.NewService(pool)
	eventID, seats := newEvent(t, pool, 300, 1)
	live, err := holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.NoError(t, err)
	// More than one batch, as after a worker was down for a while.
	const backlog = 1201
	testdb.Exec(t, pool, `INSERT INTO holds (event_id, user_id, total_cents, expires_at)
		SELECT $1, u, 5000, now() - interval '1 minute' FROM unnest($2::uuid[]) u`,
		eventID, testdb.NewUsers(t, pool, backlog))

	swept, err := holds.Sweep(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, backlog, swept)
	requireStatus(t, pool, live.ID, "active")
}

// No sweeper runs here, so this also shows that selling doesn't need one.
func TestASeatIsFreeWithinASecondOfExpiry(t *testing.T) {
	pool := testdb.OwnPool(t)
	holds := hold.NewService(pool)
	const holdSeconds = 1
	eventID, seats := newEvent(t, pool, holdSeconds, 1)
	first, err := holds.Create(t.Context(), eventID, newUser(t, pool), seats)
	require.NoError(t, err)

	next := newUser(t, pool)
	var second hold.Hold
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		second, err = holds.Create(t.Context(), eventID, next, seats)
		require.NoError(c, err)
	}, 5*time.Second, 10*time.Millisecond)

	// Both times come from Postgres, so clock differences don't matter.
	taken := second.ExpiresAt.Add(-holdSeconds * time.Second)
	wait := taken.Sub(first.ExpiresAt)
	t.Logf("seat was taken again %v after it expired", wait)
	require.GreaterOrEqual(t, wait, time.Duration(0), "taken before it expired")
	require.Less(t, wait, time.Second)
}
