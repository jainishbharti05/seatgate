package hold_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/fakepay"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

// seatHolder is implemented by hold.Service and by the broken version below.
type seatHolder interface {
	Create(ctx context.Context, eventID, userID uuid.UUID, seatIDs []int64) (hold.Hold, error)
	Release(ctx context.Context, userID, holdID uuid.UUID) error
}

func TestManyUsersOneSeatOneWinner(t *testing.T) {
	const users = 500
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 1)

	won := race(t, pool, hold.NewService(pool), eventID, testdb.NewUsers(t, pool, users), func(int) []int64 { return seats })
	t.Logf("%d users asked for 1 seat, %d got it", users, won)
	require.EqualValues(t, 1, won)
}

func TestOverlappingGroupsHaveExactlyOneWinner(t *testing.T) {
	pool := testdb.Pool(t)
	holds := hold.NewService(pool)
	users := testdb.NewUsers(t, pool, 100)
	const rounds = 50
	for range rounds {
		eventID, s := newEvent(t, pool, 300, 3)
		// Any two of these pairs share a seat, so only one can win. The third
		// is given in the opposite order, which is what invites a deadlock.
		pairs := [][]int64{{s[0], s[1]}, {s[1], s[2]}, {s[2], s[0]}}
		won := race(t, pool, holds, eventID, users, func(i int) []int64 { return pairs[i%3] })
		require.EqualValues(t, 1, won)
	}
	t.Logf("%d rounds of %d users, one winner each", rounds, len(users))
}

func TestAnExpiredSeatHasOneNewOwner(t *testing.T) {
	pool := testdb.OwnPool(t)
	holds := hold.NewService(pool)
	users := testdb.NewUsers(t, pool, 100)
	for range 20 {
		eventID, seats := newEvent(t, pool, 300, 1)
		old, err := holds.Create(t.Context(), eventID, users[0], seats)
		require.NoError(t, err)
		expire(t, pool, old.ID)

		var sweeps errgroup.Group
		for range 4 {
			sweeps.Go(func() error { _, err := holds.Sweep(t.Context()); return err })
		}
		won := race(t, pool, holds, eventID, users, func(int) []int64 { return seats })
		require.NoError(t, sweeps.Wait())
		require.EqualValues(t, 1, won)
		requireStatus(t, pool, old.ID, "expired")
	}
	testdb.RequireCleanAudits(t, pool)
}

func TestOneUserInManyTabsGetsOneHold(t *testing.T) {
	const tabs = 50
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, tabs)
	user := newUser(t, pool)
	sameUser := make([]uuid.UUID, tabs)
	for i := range sameUser {
		sameUser[i] = user
	}
	won := race(t, pool, hold.NewService(pool), eventID, sameUser, func(i int) []int64 { return seats[i : i+1] })
	require.EqualValues(t, 1, won)
}

// race lets every user ask for seats at the same moment and returns how many
// got them. Any error other than a normal refusal, such as a deadlock, fails
// the test.
func race(t *testing.T, pool *pgxpool.Pool, holds seatHolder, eventID uuid.UUID, users []uuid.UUID, seatsFor func(i int) []int64) int64 {
	t.Helper()
	openAllConnections(t, pool)
	var won atomic.Int64
	var g errgroup.Group
	start := make(chan struct{})
	for i, user := range users {
		g.Go(func() error {
			<-start // closing a channel wakes everyone who waits on it
			_, err := holds.Create(t.Context(), eventID, user, seatsFor(i))
			if err == nil {
				won.Add(1)
			}
			return ignoreRefusals(err)
		})
	}
	close(start)
	require.NoError(t, g.Wait())
	return won.Load()
}

// openAllConnections fills the pool. A new pool has one open connection, and
// on a fast machine the first request can finish on it before the second
// connection is ready. Then there would be no race at all.
func openAllConnections(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	conns := make([]*pgxpool.Conn, pool.Config().MaxConns)
	for i := range conns {
		conn, err := pool.Acquire(t.Context())
		require.NoError(t, err)
		conns[i] = conn
	}
	for _, conn := range conns {
		conn.Release()
	}
}

func ignoreRefusals(err error) error {
	if errors.Is(err, hold.ErrSeatsUnavailable) || errors.Is(err, hold.ErrHoldExists) {
		return nil
	}
	return err
}

const churnTime = 20 * time.Second

// canceler is implemented by booking.Service and by the broken version below.
type canceler interface {
	Cancel(ctx context.Context, userID, bookingID uuid.UUID) (booking.Booking, error)
}

func newCanceler(pool *pgxpool.Pool) canceler {
	return booking.NewService(pool, ticket.NewCodes([]byte("a key that only this test uses")))
}

func TestChurnNeverOversells(t *testing.T) {
	for name, sweeper := range map[string]bool{"with the sweeper": true, "without the sweeper": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.OwnPool(t)
			got := churn(t, pool, hold.NewService(pool), newCanceler(pool), sweeper)
			require.Zero(t, got.oversold)
			require.Zero(t, got.doubleHeld)
			require.Zero(t, got.unfinished, "purchases that never finished")
			require.Zero(t, got.wrongRefunds, "payments refunded when they should not be, or not refunded once in full")
			require.Positive(t, got.rebought, "no canceled seat was sold again, so canceling was not tested")
			require.Positive(t, got.resold, "no expired seat was sold again, so expiry was not tested")
			testdb.RequireCleanAudits(t, pool)
		})
	}
}

func TestManyUsersOneSeatCatchesABrokenVersion(t *testing.T) {
	const users = 500
	pool := brokenDatabase(t)
	eventID, seats := newEvent(t, pool, 300, 1)

	// Holding the first request back until a second one has also seen a free
	// seat makes the bad timing certain, so this doesn't depend on luck.
	var looked atomic.Int64
	twoLooked := make(chan struct{})
	broken := brokenHolder{hold.NewService(pool), pool, func(context.Context) error {
		if looked.Add(1) == 2 {
			close(twoLooked)
		}
		select {
		case <-twoLooked:
			return nil
		case <-time.After(30 * time.Second):
			return errors.New("no second request saw the seat as free")
		}
	}}

	won := race(t, pool, broken, eventID, testdb.NewUsers(t, pool, users), func(int) []int64 { return seats })
	t.Logf("broken version: %d users asked for 1 seat, %d got it", users, won)
	require.Greater(t, won, int64(1), "the broken version was not caught")
}

// This tests the test above. The same churn against code that checks first and
// inserts later must find oversold seats, or a clean result proves nothing.
func TestChurnCatchesABrokenVersion(t *testing.T) {
	t.Parallel()
	pool := brokenDatabase(t)
	// Any real work between the two steps leaves a gap like this one.
	gap := func(context.Context) error {
		time.Sleep(rand.N(20 * time.Millisecond))
		return nil
	}
	got := churn(t, pool, brokenHolder{hold.NewService(pool), pool, gap}, nil, true)
	require.Positive(t, got.oversold, "the broken version was not caught")
	require.Positive(t, got.doubleHeld, "the broken version was not caught")
}

// The same for canceling. This database has all its constraints, and they can't
// help: the broken version frees a seat that already belongs to someone else.
func TestChurnCatchesABrokenCancellation(t *testing.T) {
	t.Parallel()
	pool := testdb.OwnPool(t)
	got := churn(t, pool, hold.NewService(pool), brokenCanceler{pool}, true)
	require.Positive(t, got.doubleHeld, "the broken version was not caught")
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
	time.Sleep(rand.N(time.Second)) // any real work between the two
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

func brokenDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testdb.OwnPool(t)
	testdb.Exec(t, pool, `DROP INDEX seat_claims_one_live_per_seat`)
	testdb.Exec(t, pool, `DROP INDEX booking_seats_one_live_per_seat`)
	return pool
}

// brokenHolder does what a first attempt often does: look whether the seats are
// free, then take them. It has no seat locks, and its database has no unique
// indexes on seats. Two requests can both look before either one inserts.
type brokenHolder struct {
	*hold.Service // Release works as in the real one
	pool          *pgxpool.Pool
	gap           func(context.Context) error // runs between looking and taking
}

func (b brokenHolder) Create(ctx context.Context, eventID, userID uuid.UUID, seatIDs []int64) (hold.Hold, error) {
	var h hold.Hold
	err := pgx.BeginFunc(ctx, b.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		taken, err := q.CountTakenSeats(ctx, seatIDs)
		if err != nil {
			return err
		}
		if taken > 0 {
			return hold.ErrSeatsUnavailable
		}
		if err := b.gap(ctx); err != nil {
			return err
		}
		rows, err := q.InsertHold(ctx, store.InsertHoldParams{
			EventID: eventID, UserID: userID, TotalCents: seatPrice * int64(len(seatIDs)), HoldSeconds: 1,
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return hold.ErrHoldExists
		}
		h = hold.Hold{ID: rows[0].ID, ExpiresAt: rows[0].ExpiresAt}
		_, err = tx.Exec(ctx, `INSERT INTO seat_claims (hold_id, seat_id) SELECT $1, unnest($2::bigint[])`,
			h.ID, seatIDs)
		return err
	})
	return h, err
}

type churnResult struct {
	holds, bought, tooLate, resold int64
	unfinished                     int64 // purchases that got no answer
	canceled                       int64
	rebought                       int // seats sold again after a booking was canceled
	wrongRefunds                   int // payments that gave back something else than they should
	oversold                       int // seats that more than one user was told they bought
	doubleHeld                     int // seats that two users were told they had at the same moment
}

// ownership is a period in which a user was entitled to believe a seat was
// theirs. A zero end means they bought it and kept it.
type ownership struct{ from, to time.Time }

func (o ownership) overlaps(other ownership) bool {
	return (o.to.IsZero() || other.from.Before(o.to)) && (other.to.IsZero() || o.from.Before(other.to))
}

// churn lets 300 users fight over 200 seats. Everyone wants the same block of
// 40 seats, which moves through the hall. They pick 1 to 6 neighbouring seats,
// then buy, release them or walk away. Most buyers soon cancel, and click
// twice. Without a canceler, everyone keeps what they bought. A hold lasts one second, and checkout extends it
// by one more. Many checkouts and payments are timed to land right when the time
// runs out. Payments go through the real payment code and a fake Stripe.
func churn(t *testing.T, pool *pgxpool.Pool, holds seatHolder, bookings canceler, sweeper bool) churnResult {
	t.Helper()
	const users, seatCount, blockSize, holdTime = 300, 200, 40, time.Second
	eventID, seats := testdb.NewEvent(t, pool, int(holdTime.Seconds()), int(holdTime.Seconds()), seatCount)
	// People buy here again and again, and the limit has its own tests.
	testdb.Exec(t, pool, `UPDATE events SET max_seats_per_user = 1000 WHERE id = $1`, eventID)
	till := newTill(t, pool, 0.1)

	var made, bought, tooLate, canceled, unfinished atomic.Int64
	// What the users were told, kept apart from the database on purpose. If a
	// constraint were missing, the database could not be trusted to notice.
	var mu sync.Mutex
	owners := map[int64][]ownership{}
	record := func(seatIDs []int64, o ownership) {
		mu.Lock()
		defer mu.Unlock()
		for _, seat := range seatIDs {
			owners[seat] = append(owners[seat], o)
		}
	}

	var g errgroup.Group
	userIDs := testdb.NewUsers(t, pool, users)
	start := time.Now()
	running := func() bool { return time.Since(start) < churnTime }
	for _, user := range userIDs {
		g.Go(func() error {
			for running() {
				n := 1 + rand.IntN(6)
				block := int(float64(seatCount-blockSize) * min(1, time.Since(start).Seconds()/churnTime.Seconds()))
				first := block + rand.IntN(blockSize-n+1)
				picked := seats[first : first+n]

				asked := time.Now()
				h, err := holds.Create(t.Context(), eventID, user, picked)
				if err != nil {
					if err := ignoreRefusals(err); err != nil {
						return err
					}
					time.Sleep(rand.N(50 * time.Millisecond))
					continue
				}
				made.Add(1)
				// The hold began after we asked, so it can't end before this.
				mine := ownership{from: time.Now(), to: asked.Add(holdTime)}

				switch p := rand.IntN(100); {
				case p < 20: // buy, at a random moment up to just after the expiry
					time.Sleep(rand.N(holdTime + 100*time.Millisecond))
					asked := time.Now()
					result, bookingID, err := till.buy(t.Context(), user, h.ID, holdTime)
					if err != nil {
						return err
					}
					switch result {
					case confirmed:
						bought.Add(1)
						mine.to = time.Time{}
						if bookings != nil && rand.IntN(100) < 75 {
							time.Sleep(rand.N(200 * time.Millisecond))
							mine.to = time.Now()
							var clicks errgroup.Group
							for range 2 {
								clicks.Go(func() error {
									time.Sleep(rand.N(100 * time.Millisecond))
									_, err := bookings.Cancel(t.Context(), user, bookingID)
									return err
								})
							}
							if err := clicks.Wait(); err != nil {
								return err
							}
							canceled.Add(1)
						}
					case noAnswer:
						unfinished.Add(1)
					case lostAfterCheckout:
						mine.to = asked.Add(holdTime) // checkout extended it
						tooLate.Add(1)
					case lostBeforeCheckout:
						tooLate.Add(1)
					}
				case p < 70:
					time.Sleep(rand.N(200 * time.Millisecond))
					if now := time.Now(); now.Before(mine.to) {
						mine.to = now
					}
					if err := holds.Release(t.Context(), user, h.ID); err != nil {
						return err
					}
				default: // walk away and let the timer run out
					time.Sleep(rand.N(holdTime + 200*time.Millisecond))
				}
				record(picked, mine)
			}
			return nil
		})
	}
	if sweeper {
		for range 2 {
			g.Go(func() error {
				for running() {
					if _, err := hold.NewService(pool).Sweep(t.Context()); err != nil {
						return err
					}
					time.Sleep(100 * time.Millisecond)
				}
				return nil
			})
		}
	}
	require.NoError(t, g.Wait())

	got := churnResult{holds: made.Load(), bought: bought.Load(), tooLate: tooLate.Load(),
		canceled: canceled.Load(), unfinished: unfinished.Load()}
	sold := 0
	for _, periods := range owners {
		buyers, clash := 0, false
		for i, o := range periods {
			if o.to.IsZero() {
				buyers++
			}
			clash = clash || slices.ContainsFunc(periods[:i], o.overlaps)
		}
		if buyers > 0 {
			sold++
		}
		if buyers > 1 {
			got.oversold++
		}
		if clash {
			got.doubleHeld++
		}
	}
	got.resold = testdb.QueryOne[int64](t, pool, `
		SELECT count(DISTINCT c.seat_id)
		FROM seat_claims c JOIN holds h ON h.id = c.hold_id
		JOIN booking_seats bs ON bs.seat_id = c.seat_id
		WHERE h.status = 'expired'`)
	// A canceled booking stays in the table, so such a seat is there twice.
	got.rebought = testdb.QueryOne[int](t, pool, `
		SELECT count(*) FROM (SELECT FROM booking_seats GROUP BY seat_id HAVING count(*) > 1) again`)
	got.wrongRefunds = till.wrongRefunds(t, pool)
	t.Logf("%d purchases canceled, %d seats sold again after that, %d wrong refunds, %d purchases without an answer",
		got.canceled, got.rebought, got.wrongRefunds, got.unfinished)
	t.Logf("%d holds, %d purchases, %d purchases too late, %d of %d seats sold, %d oversold, %d held by two users at once",
		got.holds, got.bought, got.tooLate, sold, seatCount, got.oversold, got.doubleHeld)
	return got
}

// till is the payment side of the churn: a fake Stripe, and two workers that
// process its webhooks and finish payments. A tenth of the webhooks arrive
// twice, and dropRate of them never.
type till struct {
	fake     *fakepay.Server
	payments *payment.Service
	holds    *hold.Service
}

func newTill(t *testing.T, pool *pgxpool.Pool, dropRate float64) *till {
	t.Helper()
	const secret = "whsec_churn"
	inbox := payment.NewInbox(pool, secret)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err == nil {
			err = inbox.Receive(r.Context(), body, r.Header.Get("Stripe-Signature"))
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(receiver.Close)
	fake := fakepay.New(fakepay.Config{
		WebhookURL: receiver.URL, WebhookSecret: secret, MaxDelay: 50 * time.Millisecond, DuplicateRate: 0.1, DropRate: dropRate,
	})
	stripe := httptest.NewServer(fake)
	t.Cleanup(stripe.Close)
	// The worker has its own connections, as in cmd/seatgate. Otherwise it
	// waits behind hundreds of users and nearly every payment is late.
	workerPool, err := store.NewPool(t.Context(), pool.Config().ConnString(), 8)
	require.NoError(t, err)
	t.Cleanup(workerPool.Close)
	client := payment.NewStripe("sk_test_churn", stripe.URL)
	worker := payment.NewService(workerPool, client, slog.New(slog.DiscardHandler))

	ctx, stop := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			for ctx.Err() == nil {
				// An error here shows up as a purchase that never finishes.
				_ = worker.ProcessWebhooks(ctx)
				_ = worker.Work(ctx)
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	t.Cleanup(func() { stop(); workers.Wait(); fake.Wait() }) // runs before the servers close
	return &till{fake, payment.NewService(pool, client, slog.New(slog.DiscardHandler)), hold.NewService(pool)}
}

type purchase int

const (
	lostBeforeCheckout purchase = iota
	lostAfterCheckout
	confirmed
	noAnswer
)

// wrongRefunds waits for the refunds that are still to come. Then it asks the
// fake Stripe how much money went back for each payment: everything if the
// booking was canceled, and nothing otherwise.
func (s *till) wrongRefunds(t *testing.T, pool *pgxpool.Pool) (wrong int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return testdb.QueryOne[int](t, pool, `SELECT count(*) FROM payments WHERE status = 'refund_pending'`) == 0
	}, time.Minute, 100*time.Millisecond, "refunds that were never paid")
	rows, err := pool.Query(t.Context(), `
		SELECT p.provider_ref AS ref, CASE WHEN b.status = 'canceled' THEN p.amount_cents ELSE 0 END AS cents
		FROM payments p LEFT JOIN bookings b ON b.hold_id = p.hold_id WHERE p.provider_ref IS NOT NULL`)
	require.NoError(t, err)
	want, err := pgx.CollectRows(rows, pgx.RowToStructByName[struct {
		Ref   string
		Cents int64
	}])
	require.NoError(t, err)
	for _, p := range want {
		if s.fake.Intent(p.Ref).AmountRefunded != p.Cents {
			wrong++
		}
	}
	return wrong
}

// buy checks out, pays at a random moment up to just after the payment window,
// and then waits to be told how it ended, as a browser would.
func (s *till) buy(ctx context.Context, user, holdID uuid.UUID, window time.Duration) (purchase, uuid.UUID, error) {
	c, _, err := s.payments.Checkout(ctx, uuid.New().String(), user, holdID)
	if errors.Is(err, payment.ErrHoldEnded) {
		return lostBeforeCheckout, uuid.UUID{}, nil
	}
	if err != nil {
		return 0, uuid.UUID{}, err
	}
	time.Sleep(rand.N(window + 100*time.Millisecond))
	ref, _, _ := strings.Cut(c.ClientSecret, "_secret_")
	_ = s.fake.Pay(ref) // refused if the payment was canceled in the meantime

	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		h, err := s.holds.Get(ctx, user, holdID)
		if err != nil {
			return 0, uuid.UUID{}, err
		}
		switch {
		case h.Booking != nil && h.Booking.Status == "confirmed":
			return confirmed, h.Booking.ID, nil
		case h.Status == "expired":
			return lostAfterCheckout, uuid.UUID{}, nil
		}
	}
	return noAnswer, uuid.UUID{}, nil
}
