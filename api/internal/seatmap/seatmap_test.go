package seatmap_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

// soon is far more than a read of the seats takes, even on a busy machine.
const soon = 5 * time.Second

func newHub(t *testing.T, pool *pgxpool.Pool) *seatmap.Hub {
	return seatmap.NewHub(t.Context(), pool, slog.New(slog.DiscardHandler))
}

func watch(t *testing.T, hub *seatmap.Hub, eventID uuid.UUID) *seatmap.Viewer {
	t.Helper()
	v, err := hub.Watch(t.Context(), eventID)
	require.NoError(t, err)
	t.Cleanup(v.Close)
	return v
}

// next returns the type of the next message and the seats in it.
func next(t *testing.T, v *seatmap.Viewer) (string, map[int64]string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), soon)
	defer cancel()
	m, err := v.Next(ctx)
	require.NoError(t, err)
	return m.Event, seats(t, m)
}

func seats(t *testing.T, m seatmap.Message) map[int64]string {
	t.Helper()
	var body struct{ Seats [][2]any }
	require.NoError(t, json.Unmarshal(m.Data, &body))
	states := map[int64]string{}
	for _, pair := range body.Seats {
		states[int64(pair[0].(float64))] = pair[1].(string)
	}
	return states
}

func holdSeats(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, seatIDs ...int64) (release func()) {
	t.Helper()
	holds, user := hold.NewService(pool), testdb.NewUsers(t, pool, 1)[0]
	h, err := holds.Create(t.Context(), eventID, user, seatIDs)
	require.NoError(t, err)
	return func() { require.NoError(t, holds.Release(t.Context(), user, h.ID)) }
}

func TestAViewerGetsEverySeatAndThenOnlyChanges(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, ids := testdb.NewEvent(t, pool, 300, 600, 3)
	holdSeats(t, pool, eventID, ids[2])
	v := watch(t, newHub(t, pool), eventID)

	kind, states := next(t, v)
	require.Equal(t, "snapshot", kind)
	require.Equal(t, map[int64]string{ids[0]: "available", ids[1]: "available", ids[2]: "held"}, states)

	release := holdSeats(t, pool, eventID, ids[0])
	kind, states = next(t, v)
	require.Equal(t, "delta", kind)
	require.Equal(t, map[int64]string{ids[0]: "held"}, states)

	release()
	_, states = next(t, v)
	require.Equal(t, map[int64]string{ids[0]: "available"}, states)
}

// Nothing is written when a hold's time is up, and there is no sweeper here.
func TestAHoldThatRunsOutIsAChange(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, ids := testdb.NewEvent(t, pool, 1, 600, 1)
	holdSeats(t, pool, eventID, ids[0])
	v := watch(t, newHub(t, pool), eventID)

	_, states := next(t, v)
	require.Equal(t, map[int64]string{ids[0]: "held"}, states)
	_, states = next(t, v)
	require.Equal(t, map[int64]string{ids[0]: "available"}, states)
}

func TestAViewerWhoFallsBehindGetsEverySeatAgain(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, ids := testdb.NewEvent(t, pool, 300, 600, 3)
	hub := newHub(t, pool)
	slow, fast := watch(t, hub, eventID), watch(t, hub, eventID)
	next(t, slow)
	next(t, fast)
	for _, id := range ids[:2] {
		holdSeats(t, pool, eventID, id)
		next(t, fast)
	}

	kind, states := next(t, slow)
	require.Equal(t, "snapshot", kind)
	require.Equal(t, map[int64]string{ids[0]: "held", ids[1]: "held", ids[2]: "available"}, states)
	holdSeats(t, pool, eventID, ids[2])
	kind, _ = next(t, slow)
	require.Equal(t, "delta", kind)
}

// This is why the live map is cheap: Postgres does the same work for 1 viewer
// and for 200.
func TestViewersShareTheReads(t *testing.T) {
	pool := testdb.OwnPool(t)
	cfg := pool.Config()
	counter := &countingTracer{}
	cfg.ConnConfig.Tracer = counter
	counted, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	defer counted.Close()
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 3)

	hub := newHub(t, counted)
	var viewers sync.WaitGroup
	for range 200 {
		viewers.Go(func() {
			v, err := hub.Watch(t.Context(), eventID)
			if err != nil {
				t.Error(err)
				return
			}
			defer v.Close()
			if _, err := v.Next(t.Context()); err != nil {
				t.Error(err)
			}
			time.Sleep(time.Second)
		})
	}
	viewers.Wait()
	read := counter.count()
	require.Positive(t, read)
	require.LessOrEqual(t, read, 10) // 4 a second

	time.Sleep(time.Second) // and nobody reads for an event without viewers
	require.LessOrEqual(t, counter.count(), read+1)
}

type countingTracer struct {
	mu sync.Mutex
	n  int
}

func (c *countingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return ctx
}

func (c *countingTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *countingTracer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func TestUnknownEvent(t *testing.T) {
	pool := testdb.Pool(t)
	_, err := newHub(t, pool).Watch(t.Context(), uuid.New())
	require.ErrorIs(t, err, seatmap.ErrEventNotFound)
}

func TestAnEventWithoutSeatsIsAnEmptyList(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
	testdb.Exec(t, pool, `DELETE FROM seats WHERE event_id = $1`, eventID)
	m, err := watch(t, newHub(t, pool), eventID).Next(t.Context())
	require.NoError(t, err)
	require.JSONEq(t, `{"seats":[]}`, string(m.Data))
}

func TestViewersKeepTheMapWhilePostgresIsDown(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, ids := testdb.NewEvent(t, pool, 300, 600, 1)
	var logs safeBuffer
	hub := seatmap.NewHub(t.Context(), pool, slog.New(slog.NewTextHandler(&logs, nil)))
	v := watch(t, hub, eventID)
	next(t, v)

	testdb.Exec(t, pool, `ALTER TABLE seat_claims RENAME TO hidden`)
	require.Eventually(t, func() bool { return logs.count("seat map") > 0 }, soon, 10*time.Millisecond)
	time.Sleep(time.Second)
	require.Equal(t, 1, logs.count("seat map"), "one line for one outage")
	testdb.Exec(t, pool, `ALTER TABLE hidden RENAME TO seat_claims`)
	holdSeats(t, pool, eventID, ids[0])
	kind, states := next(t, v)
	require.Equal(t, "delta", kind)
	require.Equal(t, map[int64]string{ids[0]: "held"}, states)
}

// Someone who comes while Postgres is down gets an error, and the next one
// must not get the same error forever.
func TestAFailedStartIsNotRemembered(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
	hub := newHub(t, pool)
	testdb.Exec(t, pool, `ALTER TABLE seat_claims RENAME TO hidden`)
	_, err := hub.Watch(t.Context(), eventID)
	require.Error(t, err)
	testdb.Exec(t, pool, `ALTER TABLE hidden RENAME TO seat_claims`)
	next(t, watch(t, hub, eventID))
}

func TestViewersAreToldWhenTheServerStops(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
	ctx, stop := context.WithCancel(t.Context())
	hub := seatmap.NewHub(ctx, pool, slog.New(slog.DiscardHandler))
	v := watch(t, hub, eventID)
	next(t, v)
	stop()
	_, err := v.Next(t.Context())
	require.ErrorIs(t, err, seatmap.ErrStopped)
	_, err = hub.Watch(t.Context(), eventID)
	require.ErrorIs(t, err, seatmap.ErrStopped)
}

func TestNextGivesUpWithItsContext(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, _ := testdb.NewEvent(t, pool, 300, 600, 1)
	v := watch(t, newHub(t, pool), eventID)
	next(t, v)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := v.Next(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// The live map and the first one come from two queries, which must agree.
func TestStatesEqualTheSeatMapQuery(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, ids := testdb.NewEvent(t, pool, 1, 600, 4)
	expired := testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
		VALUES ($1, $2, 'active', 5000, now() - interval '1 second') RETURNING id`, eventID, testdb.NewUsers(t, pool, 1)[0])
	booked := testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
		VALUES ($1, $2, 'booked', 5000, now() - interval '1 second') RETURNING id`, eventID, testdb.NewUsers(t, pool, 1)[0])
	paying := testdb.QueryOne[uuid.UUID](t, pool, `
		INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
		VALUES ($1, $2, 'paying', 5000, now() + interval '1 hour') RETURNING id`, eventID, testdb.NewUsers(t, pool, 1)[0])
	for i, id := range []uuid.UUID{expired, booked, paying} {
		testdb.Exec(t, pool, `INSERT INTO seat_claims (hold_id, seat_id) VALUES ($1, $2)`, id, ids[i])
	}

	rows, err := store.New(pool).SeatMap(t.Context(), eventID)
	require.NoError(t, err)
	want := map[int64]string{}
	for _, row := range rows {
		want[row.SeatID] = row.State
	}
	_, got := next(t, watch(t, newHub(t, pool), eventID))
	require.Equal(t, want, got)
	require.Equal(t, map[int64]string{ids[0]: "available", ids[1]: "sold", ids[2]: "held", ids[3]: "available"}, got)
}

// safeBuffer can be written and read at the same time.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) count(text string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Count(b.buf.Bytes(), []byte(text))
}
