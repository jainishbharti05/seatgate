package testdb

import (
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// SeatPrice is what every seat of NewEvent costs, in cents.
const SeatPrice = 5000

// NewEvent creates an event with one row of seats and returns the seat ids.
func NewEvent(t *testing.T, pool *pgxpool.Pool, holdSeconds, paymentSeconds, seats int) (uuid.UUID, []int64) {
	t.Helper()
	eventID := QueryOne[uuid.UUID](t, pool, `
		INSERT INTO events (name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds, payment_seconds)
		VALUES ('Test', 'Hall', now() + interval '1 day', now(), now(), 100, $1, $2) RETURNING id`, holdSeconds, paymentSeconds)
	seatIDs := QueryOne[[]int64](t, pool, `
		WITH section AS (
			INSERT INTO sections (event_id, name, price_cents, position)
			VALUES ($1, 'Floor', $2, 1) RETURNING id, event_id
		), new_seats AS (
			INSERT INTO seats (event_id, section_id, row_label, seat_number)
			SELECT event_id, id, 'A', n FROM section, generate_series(1, $3::int) n RETURNING id
		)
		SELECT array_agg(id ORDER BY id) FROM new_seats`, eventID, SeatPrice, seats)
	return eventID, seatIDs
}

func NewUsers(t *testing.T, pool *pgxpool.Pool, count int) []uuid.UUID {
	t.Helper()
	return QueryOne[[]uuid.UUID](t, pool, `
		WITH new_users AS (
			INSERT INTO users (email)
			SELECT gen_random_uuid() || '@example.com' FROM generate_series(1, $1::int) RETURNING id
		)
		SELECT array_agg(id) FROM new_users`, count)
}

// RequireCleanAudits runs the queries that must never return a row.
func RequireCleanAudits(t *testing.T, pool *pgxpool.Pool) {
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
	unbooked, err := q.AuditCapturedWithoutBooking(t.Context())
	require.NoError(t, err)
	require.Empty(t, unbooked, "payments captured without a confirmed booking")
}

func QueryOne[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	require.NoError(t, pool.QueryRow(t.Context(), sql, args...).Scan(&v))
	return v
}

func Exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	_, err := pool.Exec(t.Context(), sql, args...)
	require.NoError(t, err)
}
