package hold_test

import (
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const seatPrice = 5000

// newEvent creates an event with one row of seats and returns the seat ids.
func newEvent(t *testing.T, pool *pgxpool.Pool, holdSeconds, seats int) (uuid.UUID, []int64) {
	t.Helper()
	eventID := queryOne[uuid.UUID](t, pool, `
		INSERT INTO events (name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds)
		VALUES ('Test', 'Hall', now() + interval '1 day', now(), now(), 100, $1) RETURNING id`, holdSeconds)
	seatIDs := queryOne[[]int64](t, pool, `
		WITH section AS (
			INSERT INTO sections (event_id, name, price_cents, position)
			VALUES ($1, 'Floor', $2, 1) RETURNING id, event_id
		), new_seats AS (
			INSERT INTO seats (event_id, section_id, row_label, seat_number)
			SELECT event_id, id, 'A', n FROM section, generate_series(1, $3::int) n RETURNING id
		)
		SELECT array_agg(id ORDER BY id) FROM new_seats`, eventID, seatPrice, seats)
	return eventID, seatIDs
}

func newUsers(t *testing.T, pool *pgxpool.Pool, count int) []uuid.UUID {
	t.Helper()
	return queryOne[[]uuid.UUID](t, pool, `
		WITH new_users AS (
			INSERT INTO users (email)
			SELECT gen_random_uuid() || '@example.com' FROM generate_series(1, $1::int) RETURNING id
		)
		SELECT array_agg(id) FROM new_users`, count)
}

func newUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return newUsers(t, pool, 1)[0]
}

// expire moves a hold's expiry into the past, so tests don't have to wait.
func expire(t *testing.T, pool *pgxpool.Pool, holdID uuid.UUID) {
	t.Helper()
	exec(t, pool, `UPDATE holds SET expires_at = now() - interval '1 second' WHERE id = $1`, holdID)
}

func requireStatus(t *testing.T, pool *pgxpool.Pool, holdID uuid.UUID, want string) {
	t.Helper()
	require.Equal(t, want, queryOne[string](t, pool, `SELECT status FROM holds WHERE id = $1`, holdID))
}

// requireCleanAudits runs the queries that must never return a row.
func requireCleanAudits(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	q := store.New(pool)
	soldTwice, err := q.AuditSeatsSoldTwice(t.Context())
	require.NoError(t, err)
	require.Empty(t, soldTwice, "seats sold twice")
	drift, err := q.AuditClaimDrift(t.Context())
	require.NoError(t, err)
	require.Empty(t, drift, "claims that disagree with their hold")
	mismatch, err := q.AuditBookingMismatch(t.Context())
	require.NoError(t, err)
	require.Empty(t, mismatch, "bookings whose seats differ from their hold")
}

func queryOne[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	require.NoError(t, pool.QueryRow(t.Context(), sql, args...).Scan(&v))
	return v
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	_, err := pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}
