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

// NewTitleAndVenue returns what every event needs: something to see and a place.
// All tests on one database share them.
func NewTitleAndVenue(t *testing.T, pool *pgxpool.Pool) (titleID, venueID uuid.UUID) {
	t.Helper()
	titleID = QueryOne[uuid.UUID](t, pool, `
		INSERT INTO titles (name, category) VALUES ('Test', 'concert')
		ON CONFLICT (category, lower(name)) WHERE tmdb_id IS NULL DO UPDATE SET name = titles.name RETURNING id`)
	venueID = QueryOne[uuid.UUID](t, pool, `
		INSERT INTO venues (name, city) VALUES ('Hall', 'Mumbai')
		ON CONFLICT (lower(city), lower(name)) DO UPDATE SET name = venues.name RETURNING id`)
	return titleID, venueID
}

// NewEvent creates an event with one row of seats and returns the seat ids. It is
// far enough away that its bookings can still be canceled.
func NewEvent(t *testing.T, pool *pgxpool.Pool, holdSeconds, paymentSeconds, seats int) (uuid.UUID, []int64) {
	t.Helper()
	titleID, venueID := NewTitleAndVenue(t, pool)
	eventID := QueryOne[uuid.UUID](t, pool, `
		INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute, hold_seconds, payment_seconds)
		VALUES ($1, $2, now() + interval '2 days', now(), now(), 100, $3, $4) RETURNING id`, titleID, venueID, holdSeconds, paymentSeconds)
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

// SellSeat sells a free seat to a new user, without going through a payment, and
// returns the id of its ticket.
func SellSeat(t *testing.T, pool *pgxpool.Pool, eventID uuid.UUID, seatID int64) (ticketID int64) {
	t.Helper()
	return SellSeats(t, pool, eventID, NewUsers(t, pool, 1)[0], []int64{seatID})[0]
}

// SellSeats does the same for several seats and someone who already exists.
func SellSeats(t *testing.T, pool *pgxpool.Pool, eventID, userID uuid.UUID, seatIDs []int64) (ticketIDs []int64) {
	t.Helper()
	// The rows refer to each other, but foreign keys are checked at the end of a
	// statement, so one is enough.
	return QueryOne[[]int64](t, pool, `
		WITH hold AS (
			INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
			VALUES ($1, $2, 'booked', $3, now()) RETURNING *
		), claims AS (
			INSERT INTO seat_claims (hold_id, seat_id) SELECT id, unnest($4::bigint[]) FROM hold
		), booking AS (
			INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
			SELECT id, event_id, user_id, 'confirmed', total_cents FROM hold RETURNING id
		), sold AS (
			INSERT INTO booking_seats (seat_id, booking_id) SELECT unnest($4::bigint[]), id FROM booking
		), printed AS (
			INSERT INTO tickets (seat_id, booking_id) SELECT unnest($4::bigint[]), id FROM booking RETURNING id
		)
		SELECT array_agg(id) FROM printed`,
		eventID, userID, SeatPrice*len(seatIDs), seatIDs)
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
	tickets, err := q.AuditTicketMismatch(t.Context())
	require.NoError(t, err)
	require.Empty(t, tickets, "paid seats without a ticket, or tickets without a paid seat")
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
