package monitor_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/monitor"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/testotel"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// watch starts a monitor for one test.
func watch(t *testing.T, pool *pgxpool.Pool, redisURL string) *waitroom.Room {
	t.Helper()
	testotel.Start()
	rdb, err := waitroom.Connect(redisURL)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rdb.Close() })
	room := waitroom.NewRoom(rdb, pool, waitroom.NewTokens([]byte("a key that only this package uses")), slog.New(slog.DiscardHandler))
	stop, err := monitor.Start(pool, room, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	t.Cleanup(stop)
	return room
}

func value(t *testing.T, name string, attrs ...attribute.KeyValue) float64 {
	t.Helper()
	v, found := testotel.Value(t, name, attrs...)
	require.True(t, found, name)
	return v
}

func TestTheQueueOfEachOpenSale(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 3)
	room := watch(t, pool, testdb.RedisURL(t))
	event := attribute.String("event_id", eventID.String())

	// At 1 a minute the first one gets in and two have to wait.
	testdb.Exec(t, pool, `UPDATE events SET admit_per_minute = 1`)
	users := testdb.NewUsers(t, pool, 3)
	for _, user := range users {
		_, err := room.Join(t.Context(), eventID, user)
		require.NoError(t, err)
	}
	_, err := hold.NewService(pool).Create(t.Context(), eventID, users[0], seats[:1])
	require.NoError(t, err)

	require.EqualValues(t, 2, value(t, "seatgate.queue.length", event))
	require.EqualValues(t, 1, value(t, "seatgate.queue.admitted", event))
	require.EqualValues(t, 1, value(t, "seatgate.queue.admission_rate", event))
	require.EqualValues(t, 2, value(t, "seatgate.seats.available", event))

	// People in the lobby wait for the sale, not for us.
	testdb.Exec(t, pool, `UPDATE events SET sale_starts_at = now() + interval '1 hour'`)
	require.Zero(t, value(t, "seatgate.queue.admission_rate", event))

	testdb.Exec(t, pool, `UPDATE events SET lobby_opens_at = now() - interval '2 hours', sale_starts_at = now() - interval '2 hours', starts_at = now() - interval '1 hour'`)
	_, found := testotel.Value(t, "seatgate.queue.length", event)
	require.False(t, found, "an event that is over")
}

func TestHowLongExpiredHoldsWaitForTheSweeper(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 1)
	watch(t, pool, testdb.RedisURL(t))
	holds := hold.NewService(pool)
	_, err := holds.Create(t.Context(), eventID, testdb.NewUsers(t, pool, 1)[0], seats)
	require.NoError(t, err)
	require.Zero(t, value(t, "seatgate.hold.expiry_lag"))

	testdb.Exec(t, pool, `UPDATE holds SET expires_at = now() - interval '40 seconds'`)
	require.InDelta(t, 40, value(t, "seatgate.hold.expiry_lag"), 5)

	_, err = holds.Sweep(t.Context())
	require.NoError(t, err)
	require.Zero(t, value(t, "seatgate.hold.expiry_lag"))
}

// Each case is one payment, and how many seconds it should have been finished
// by now.
func TestTheOldestUnfinishedPayment(t *testing.T) {
	cases := map[string]struct {
		payment, hold string // the status of each
		created, due  string // of the payment, from now
		closed        string // the hold, from now, or empty
		want          float64
	}{
		"the shopper is still paying":      {"requires_payment", "paying", "-300 s", "10 s", "", 0},
		"nobody asks Stripe about it":      {"requires_payment", "paying", "-300 s", "-50 s", "", 50},
		"it can't be created":              {"creating", "paying", "-70 s", "5 s", "", 70},
		"the capture fails and is retried": {"capture_pending", "booked", "-300 s", "5 s", "-90 s", 90},
		"the cancel fails and is retried":  {"cancel_pending", "expired", "-300 s", "5 s", "-80 s", 80},
		"it is finished":                   {"captured", "booked", "-300 s", "-300 s", "-300 s", 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			pool := testdb.OwnPool(t)
			eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
			watch(t, pool, testdb.RedisURL(t))
			var closed *string
			if c.closed != "" {
				closed = &c.closed
			}
			testdb.Exec(t, pool, `
				WITH h AS (
					INSERT INTO holds (event_id, user_id, status, total_cents, expires_at, closed_at)
					VALUES ($1, $2, $3, 5000, now() + interval '5 minutes', now() + $4::text::interval) RETURNING id
				)
				INSERT INTO payments (hold_id, amount_cents, currency, status, created_at, next_attempt_at)
				SELECT id, 5000, 'usd', $5, now() + $6::text::interval, now() + $7::text::interval FROM h`,
				eventID, testdb.NewUsers(t, pool, 1)[0], c.hold, closed, c.payment, c.created, c.due)
			require.InDelta(t, c.want, value(t, "seatgate.payment.oldest_unfinished"), 5)
		})
	}
}

// Without this, a queue would simply disappear from the metrics when Redis is
// down, and no alert would say so.
func TestADatabaseThatDoesNotAnswerIsReported(t *testing.T) {
	up := func(dependency string) float64 {
		return value(t, "seatgate.dependency.up", attribute.String("dependency", dependency))
	}
	t.Run("none", func(t *testing.T) {
		watch(t, testdb.OwnPool(t), testdb.RedisURL(t))
		require.EqualValues(t, 1, up("postgres"))
		require.EqualValues(t, 1, up("redis"))
	})
	t.Run("redis", func(t *testing.T) {
		pool := testdb.OwnPool(t)
		eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
		watch(t, pool, "redis://127.0.0.1:1/0")
		start := time.Now()
		require.Zero(t, up("redis"))
		require.EqualValues(t, 1, up("postgres"))
		require.Less(t, time.Since(start), 10*time.Second)
		_, found := testotel.Value(t, "seatgate.queue.length", attribute.String("event_id", eventID.String()))
		require.False(t, found, "an unknown length is not 0")
	})
	t.Run("postgres", func(t *testing.T) {
		pool, err := store.NewPool(t.Context(), "postgres://seatgate@127.0.0.1:1/seatgate", 1)
		require.NoError(t, err)
		defer pool.Close()
		watch(t, pool, testdb.RedisURL(t))
		require.Zero(t, up("postgres"))
		require.EqualValues(t, 1, up("redis"))
	})
}
