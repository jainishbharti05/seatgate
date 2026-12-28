//go:build lockbench

package lockbench_test

import (
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/lockbench"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

const holdSeconds, paymentSeconds = 20, 60

// shop is one event whose seats are locked in Redis.
type shop struct {
	t        *testing.T
	pool     *pgxpool.Pool
	rdb      *redis.Client
	holds    *lockbench.Holds
	payments *lockbench.Payments
	worker   *payment.Service
	fake     *fakepay.Server
	eventID  uuid.UUID
	seats    []int64
}

func newShop(t *testing.T, owner lockbench.Owner) *shop {
	t.Helper()
	s := &shop{t: t, pool: testdb.OwnPool(t), rdb: testdb.Redis(t), fake: fakepay.New(fakepay.Config{})}
	require.NoError(t, lockbench.Prepare(t.Context(), s.pool, owner))
	s.eventID, s.seats = testdb.NewEvent(t, s.pool, holdSeconds, paymentSeconds, 4)
	stripe := httptest.NewServer(s.fake)
	t.Cleanup(stripe.Close)
	s.worker = payment.NewService(s.pool, payment.NewStripe("sk_test_lockbench", stripe.URL), slog.New(slog.DiscardHandler))
	s.holds = lockbench.NewHolds(s.pool, s.rdb)
	s.payments = lockbench.NewPayments(s.worker, s.holds)
	return s
}

func (s *shop) user() uuid.UUID { return testdb.NewUsers(s.t, s.pool, 1)[0] }

func (s *shop) hold(user uuid.UUID, seats []int64) (hold.Hold, error) {
	h, _, err := s.holds.CreateOnce(s.t.Context(), uuid.New().String(), s.eventID, user, seats)
	return h, err
}

func (s *shop) mustHold(user uuid.UUID, seats []int64) hold.Hold {
	s.t.Helper()
	h, err := s.hold(user, seats)
	require.NoError(s.t, err)
	return h
}

// loseLocks is what an expired lock and a Redis that comes back empty have in
// common.
func (s *shop) loseLocks() {
	s.t.Helper()
	keys, err := s.rdb.Keys(s.t.Context(), "*"+s.eventID.String()+"*").Result()
	require.NoError(s.t, err)
	require.NotEmpty(s.t, keys, "there are no locks to lose")
	require.NoError(s.t, s.rdb.Del(s.t.Context(), keys...).Err())
}

// checkout starts a payment and returns the PaymentIntent's id.
func (s *shop) checkout(user uuid.UUID, h hold.Hold) string {
	s.t.Helper()
	_, _, err := s.payments.Checkout(s.t.Context(), uuid.New().String(), user, h.ID)
	require.NoError(s.t, err)
	return testdb.QueryOne[string](s.t, s.pool, `SELECT provider_ref FROM payments WHERE hold_id = $1`, h.ID)
}

// pay authorizes the card and lets the worker do everything that follows.
func (s *shop) pay(ref string) {
	s.t.Helper()
	require.NoError(s.t, s.fake.Pay(ref))
	for range 2 { // book and then capture, or refuse and then cancel
		testdb.Exec(s.t, s.pool, `UPDATE payments SET next_attempt_at = now()`)
		require.NoError(s.t, s.worker.Work(s.t.Context()))
	}
}

func (s *shop) status(user uuid.UUID, h hold.Hold) string {
	s.t.Helper()
	now, err := s.holds.Get(s.t.Context(), user, h.ID)
	require.NoError(s.t, err)
	return now.Status
}

func (s *shop) states() []string {
	s.t.Helper()
	rows, err := s.holds.SeatStates(s.t.Context(), s.eventID)
	require.NoError(s.t, err)
	var states []string
	for i, row := range rows {
		require.Equal(s.t, s.seats[i], row.SeatID)
		states = append(states, row.State)
	}
	return states
}

func TestWhileTheLocksLastOneUserGetsTheSeat(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	var won atomic.Int64
	var g errgroup.Group
	for _, user := range testdb.NewUsers(t, s.pool, 200) {
		g.Go(func() error {
			_, _, err := s.holds.CreateOnce(t.Context(), user.String(), s.eventID, user, s.seats[:1])
			if err == nil {
				won.Add(1)
				return nil
			}
			require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
			return nil
		})
	}
	require.NoError(t, g.Wait())
	require.EqualValues(t, 1, won.Load())
}

func TestAHoldGetsAllItsSeatsOrNone(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	s.mustHold(s.user(), s.seats[1:2])
	_, err := s.hold(s.user(), s.seats[:3])
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
	require.Equal(t, []string{"available", "held", "available", "available"}, s.states())
}

// The two tests below are the reason for the comparison.
func TestLostLocksAndTheFinalConstraint(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	first, second := s.user(), s.user()
	a := s.mustHold(first, s.seats[:2])
	refA := s.checkout(first, a)
	s.loseLocks()
	b := s.mustHold(second, s.seats[1:3])
	refB := s.checkout(second, b)

	s.pay(refA)
	s.pay(refB)
	require.Equal(t, "booked", s.status(first, a))
	require.Equal(t, "released", s.status(second, b))
	require.Equal(t, "succeeded", s.fake.Intent(refA).Status)
	require.Equal(t, "canceled", s.fake.Intent(refB).Status, "the second shopper must not pay")
	testdb.RequireCleanAudits(t, s.pool)
}

func TestLostLocksWithoutTheFinalConstraint(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	first, second := s.user(), s.user()
	a := s.mustHold(first, s.seats[:2])
	refA := s.checkout(first, a)
	s.loseLocks()
	b := s.mustHold(second, s.seats[1:3])
	refB := s.checkout(second, b)

	s.pay(refA)
	s.pay(refB)
	require.Equal(t, "booked", s.status(first, a))
	require.Equal(t, "booked", s.status(second, b))
	require.Equal(t, 1, testdb.QueryOne[int](t, s.pool,
		`SELECT count(*) FROM (SELECT FROM booking_seats WHERE live GROUP BY seat_id HAVING count(*) > 1) twice`), "seats sold twice")
}

func TestASoldSeatStaysSoldWithoutItsLock(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	user := s.user()
	s.pay(s.checkout(user, s.mustHold(user, s.seats[:1])))
	s.loseLocks()
	_, err := s.hold(s.user(), s.seats[:2])
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
	require.Equal(t, []string{"sold", "available", "available", "available"}, s.states(), "the refused hold must not keep a lock")
}

func TestCheckoutExtendsTheLock(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	user := s.user()
	h := s.mustHold(user, s.seats[:1])
	ttl := func() time.Duration {
		keys, err := s.rdb.Keys(t.Context(), "*"+s.eventID.String()+"*").Result()
		require.NoError(t, err)
		require.Len(t, keys, 1)
		left, err := s.rdb.PTTL(t.Context(), keys[0]).Result()
		require.NoError(t, err)
		return left
	}
	require.InDelta(t, holdSeconds, ttl().Seconds(), 5)
	s.checkout(user, h)
	require.InDelta(t, paymentSeconds, ttl().Seconds(), 5)
}

func TestCheckoutWithoutTheLockIsRefused(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	user := s.user()
	h := s.mustHold(user, s.seats[:1])
	s.loseLocks()
	_, _, err := s.payments.Checkout(t.Context(), "checkout-key", user, h.ID)
	require.ErrorIs(t, err, payment.ErrHoldEnded)
	require.Equal(t, "released", s.status(user, h))
}

func TestReleaseFreesOnlyOnesOwnLocks(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	first, second := s.user(), s.user()
	a := s.mustHold(first, s.seats[:2])
	require.NoError(t, s.holds.Release(t.Context(), first, a.ID))
	require.Equal(t, []string{"available", "available", "available", "available"}, s.states())

	a = s.mustHold(first, s.seats[:1])
	s.loseLocks()
	s.mustHold(second, s.seats[:1])
	require.NoError(t, s.holds.Release(t.Context(), first, a.ID))
	require.Equal(t, "held", s.states()[0], "the lock of the second user is gone")
}

func TestARepeatedRequestGetsTheSameHold(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	user := s.user()
	create := func() (hold.Hold, bool) {
		h, replayed, err := s.holds.CreateOnce(t.Context(), "same-key", s.eventID, user, s.seats[:2])
		require.NoError(t, err)
		return h, replayed
	}
	first, replayed := create()
	require.False(t, replayed)
	again, replayed := create()
	require.True(t, replayed)
	require.Equal(t, first, again)
	require.EqualValues(t, 2*testdb.SeatPrice, first.TotalCents)

	// Repeated once more after the hold has ended, it must not lock anything.
	require.NoError(t, s.holds.Release(t.Context(), user, first.ID))
	create()
	require.Equal(t, []string{"available", "available", "available", "available"}, s.states())
}

func TestRefusals(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	user := s.user()
	_, err := s.hold(user, nil)
	require.ErrorIs(t, err, hold.ErrInvalidSeats)
	_, err = s.hold(user, []int64{s.seats[0], s.seats[0]})
	require.ErrorIs(t, err, hold.ErrInvalidSeats)
	_, err = s.hold(user, []int64{s.seats[0], 1 << 40})
	require.ErrorIs(t, err, hold.ErrUnknownSeat)
	_, err = s.hold(user, []int64{1, 2, 3, 4, 5, 6, 7})
	require.ErrorIs(t, err, hold.ErrTooManySeats)
	_, _, err = s.holds.CreateOnce(t.Context(), "some-key", uuid.New(), user, s.seats[:1])
	require.ErrorIs(t, err, hold.ErrEventNotFound)

	open := s.mustHold(user, s.seats[:1])
	_, err = s.hold(user, s.seats[1:2])
	var exists *hold.ExistsError
	require.ErrorAs(t, err, &exists)
	require.Equal(t, open.ID, exists.HoldID)
	require.Equal(t, "available", s.states()[1], "the refused hold must not keep a lock")
}

func TestTheSweeperLeavesPaymentsTheirTime(t *testing.T) {
	s := newShop(t, lockbench.RedisUnchecked)
	idle, payer := s.user(), s.user()
	abandoned, paying := s.mustHold(idle, s.seats[:1]), s.mustHold(payer, s.seats[1:2])
	s.checkout(payer, paying)
	expiredFor := func(seconds int) {
		testdb.Exec(t, s.pool, `UPDATE holds SET expires_at = now() - make_interval(secs => $1::int)`, seconds)
	}

	expiredFor(1)
	n, err := s.holds.Sweep(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Equal(t, "expired", s.status(idle, abandoned))
	require.Equal(t, "paying", s.status(payer, paying))

	expiredFor(60)
	n, err = s.holds.Sweep(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Equal(t, "expired", s.status(payer, paying))
	require.Equal(t, "cancel_pending", testdb.QueryOne[string](t, s.pool, `SELECT status FROM payments`))
}

func TestWithoutRedisNothingCanBeHeld(t *testing.T) {
	s := newShop(t, lockbench.RedisChecked)
	gone, err := waitroom.Connect("redis://127.0.0.1:1")
	require.NoError(t, err)
	defer gone.Close()
	_, _, err = lockbench.NewHolds(s.pool, gone).CreateOnce(t.Context(), "some-key", s.eventID, s.user(), s.seats[:1])
	require.ErrorIs(t, err, waitroom.ErrUnavailable)
	require.Zero(t, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM holds`))
}

func TestMeasureSpeed(t *testing.T) {
	s := newShop(t, lockbench.Postgres)
	for name, holds := range map[string]lockbench.Holder{"redis": s.holds, "postgres": hold.NewService(s.pool)} {
		eventID, _ := testdb.NewEvent(t, s.pool, holdSeconds, paymentSeconds, 500)
		got, err := lockbench.MeasureSpeed(t.Context(), s.pool, holds, eventID, 300*time.Millisecond)
		require.NoError(t, err, name)
		require.Positive(t, got.Holds, name)
		require.Positive(t, got.Refusals, name)
		require.Zero(t, testdb.QueryOne[int](t, s.pool, `
			SELECT count(*) FROM holds WHERE event_id = $1 AND status = 'active'`, eventID), "holds left behind")
	}
}
