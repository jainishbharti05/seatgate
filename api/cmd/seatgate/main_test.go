package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// TestMain lets the test binary also be the real program, so tests can start it
// as a separate process and kill it. The variable is set only by startProcess.
func TestMain(m *testing.M) {
	if command := os.Getenv(runAsVariable); command != "" {
		if err := run(context.Background(), []string{command}, os.Getenv, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRunExplainsItsCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"api", "extra"}} {
		err := run(t.Context(), args, func(string) string { return "" }, io.Discard)
		require.ErrorContains(t, err, "usage: seatgate api|worker|migrate|import-movies")
	}
}

func TestCommandsNameTheSettingsTheyMiss(t *testing.T) {
	getenv := func(name string) string {
		return map[string]string{"DATABASE_URL": "postgres://x"}[name]
	}
	err := run(t.Context(), []string{"api"}, getenv, io.Discard)
	for _, name := range []string{"SESSION_KEY", "TOKEN_KEY", "TICKET_KEY", "REDIS_URL", "STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET"} {
		require.ErrorContains(t, err, name+" is required")
	}
	err = run(t.Context(), []string{"worker"}, getenv, io.Discard)
	require.ErrorContains(t, err, "STRIPE_SECRET_KEY is required")
	require.ErrorContains(t, err, "REDIS_URL is required")
	require.ErrorContains(t, err, "TICKET_KEY is required")
	require.ErrorContains(t, err, "PUBLIC_URL is required")
	err = run(t.Context(), []string{"import-movies"}, getenv, io.Discard)
	require.ErrorContains(t, err, "TMDB_READ_TOKEN is required")
}

func TestWorkerExpiresHoldsAdmitsPeopleAndStopsWhenAsked(t *testing.T) {
	pool := testdb.OwnPool(t)
	titleID, venueID := testdb.NewTitleAndVenue(t, pool)
	var holdID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), `
		WITH u AS (INSERT INTO users (email) VALUES ('a@example.com') RETURNING id),
		e AS (
			INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
			VALUES ($1, $2, now() + interval '1 day', now(), now(), 100) RETURNING id
		)
		INSERT INTO holds (event_id, user_id, total_cents, expires_at)
		SELECT e.id, u.id, 5000, now() + interval '1 second' FROM e, u RETURNING id`, titleID, venueID).Scan(&holdID))

	// Someone waits, because admissions are paused until the worker starts.
	eventID, user := testdb.QueryOne[uuid.UUID](t, pool, `UPDATE events SET admit_per_minute = 0 RETURNING id`), uuid.New()
	room := waitroom.NewRoom(testdb.Redis(t), pool, waitroom.NewTokens([]byte("a key that only this test uses")), slog.New(slog.DiscardHandler))
	place, err := room.Join(t.Context(), eventID, user)
	require.NoError(t, err)
	require.Equal(t, "waiting", place.Status)
	testdb.Exec(t, pool, `UPDATE events SET admit_per_minute = 100`)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	getenv := func(name string) string {
		return map[string]string{
			"DATABASE_URL": pool.Config().ConnString(), "REDIS_URL": testdb.RedisURL(t), "STRIPE_SECRET_KEY": "sk_test_unused", "STRIPE_API_BASE": "http://127.0.0.1:1",
			"TICKET_KEY": "a key that only this test uses...", "PUBLIC_URL": "http://localhost:8080",
		}[name]
	}
	go func() { stopped <- run(ctx, []string{"worker"}, getenv, io.Discard) }()

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var status string
		require.NoError(c, pool.QueryRow(t.Context(), `SELECT status FROM holds WHERE id = $1`, holdID).Scan(&status))
		require.Equal(c, "expired", status)
		place, err := room.Poll(t.Context(), eventID, user, "")
		require.NoError(c, err)
		require.Equal(c, "admitted", place.Status)
	}, 10*time.Second, 50*time.Millisecond)

	stop()
	require.NoError(t, <-stopped)
}

func TestServeFinishesRequestsInProgressBeforeStopping(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, stop := context.WithCancel(t.Context())
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		stop() // the shutdown signal arrives while this request is running
		for {  // wait until the server has stopped accepting connections
			conn, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				break
			}
			conn.Close()
		}
		io.WriteString(w, "done")
	})

	served := make(chan error, 1)
	go func() { served <- serve(ctx, slog.New(slog.DiscardHandler), ln, handler) }()

	res, err := http.Get("http://" + ln.Addr().String())
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, "done", string(body))
	require.NoError(t, <-served)
}

// Requests end after 5 seconds and the server stops reading after 10, but a page
// stays open for as long as someone looks at it. A shutdown must not wait for it.
func TestTheLiveSeatMapOutlastsTheTimeoutsAndEndsOnShutdown(t *testing.T) {
	t.Parallel()
	pool := testdb.OwnPool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close()) // the api takes the port that was free
	getenv := func(name string) string {
		return map[string]string{
			"DATABASE_URL": pool.Config().ConnString(), "REDIS_URL": testdb.RedisURL(t), "HTTP_ADDR": addr,
			"SESSION_KEY": "a key that only this test uses...", "TOKEN_KEY": "a key that only this test uses...",
			"TICKET_KEY":        "a key that only this test uses...",
			"STRIPE_SECRET_KEY": "sk_test_unused", "STRIPE_WEBHOOK_SECRET": "unused", "STRIPE_API_BASE": "http://127.0.0.1:1",
		}[name]
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, []string{"api"}, getenv, io.Discard) }()

	var res *http.Response
	require.Eventually(t, func() (ok bool) {
		var err error
		res, err = http.Get("http://" + addr + "/api/events/" + eventID.String() + "/seats/stream")
		return err == nil
	}, 10*time.Second, 50*time.Millisecond)
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	readUntil := func(prefix string) {
		for lines.Scan() {
			if strings.HasPrefix(lines.Text(), prefix) {
				return
			}
		}
		t.Fatalf("the stream ended before %q: %v", prefix, lines.Err())
	}
	readUntil("event: snapshot")
	time.Sleep(11 * time.Second)
	_, err = hold.NewService(pool).Create(t.Context(), eventID, testdb.NewUsers(t, pool, 1)[0], seats)
	require.NoError(t, err)
	readUntil("event: delta")

	stop()
	select {
	case err := <-stopped:
		require.NoError(t, err)
	case <-time.After(shutdownTimeout / 2):
		t.Fatal("the shutdown waits for the stream")
	}
}

// Behind a load balancer, an instance that stops keeps working until the load
// balancer has seen the failing health check and sends its requests elsewhere.
func TestTheAPIKeepsServingForAMomentWhenItStops(t *testing.T) {
	t.Parallel()
	pool := testdb.OwnPool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close()) // the api takes the port that was free
	const delay = 3 * time.Second
	getenv := func(name string) string {
		return map[string]string{
			"DATABASE_URL": pool.Config().ConnString(), "REDIS_URL": testdb.RedisURL(t), "HTTP_ADDR": addr,
			"SESSION_KEY": "a key that only this test uses...", "TOKEN_KEY": "a key that only this test uses...",
			"TICKET_KEY":        "a key that only this test uses...",
			"STRIPE_SECRET_KEY": "sk_test_unused", "STRIPE_WEBHOOK_SECRET": "unused", "STRIPE_API_BASE": "http://127.0.0.1:1",
			"SHUTDOWN_DELAY": delay.String(),
		}[name]
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, []string{"api"}, getenv, io.Discard) }()
	status := func(path string) int {
		res, err := http.Get("http://" + addr + path)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	require.Eventually(t, func() bool { return status("/healthz") == http.StatusOK }, 10*time.Second, 50*time.Millisecond)
	stream, err := http.Get("http://" + addr + "/api/events/" + eventID.String() + "/seats/stream")
	require.NoError(t, err)
	defer stream.Body.Close()

	stop()
	stoppedAt := time.Now()
	require.Equal(t, http.StatusServiceUnavailable, status("/healthz"))
	require.Equal(t, http.StatusOK, status("/api/events"))
	// A stream that ended now would come back to this same instance.
	_, err = hold.NewService(pool).Create(t.Context(), eventID, testdb.NewUsers(t, pool, 1)[0], seats)
	require.NoError(t, err)
	lines := bufio.NewScanner(stream.Body)
	sawDelta := false
	for lines.Scan() { // until the stream ends
		sawDelta = sawDelta || strings.HasPrefix(lines.Text(), "event: delta")
	}
	require.True(t, sawDelta, "the live seat map stopped before the delay was over")
	require.NoError(t, <-stopped)
	require.GreaterOrEqual(t, time.Since(stoppedAt), delay)
}
