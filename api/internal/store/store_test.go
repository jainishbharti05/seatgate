package store_test

import (
	"database/sql"
	"log/slog"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"io/fs"

	"github.com/jainishbharti05/seatgate/api/db"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func TestMigrateIsSafeToRunFromSeveralInstancesAtOnce(t *testing.T) {
	url := testdb.EmptyDatabase(t)
	var g errgroup.Group
	for range 4 {
		g.Go(func() error {
			return store.Migrate(t.Context(), url, slog.New(slog.DiscardHandler))
		})
	}
	require.NoError(t, g.Wait())

	pool, err := store.NewPool(t.Context(), url, 1)
	require.NoError(t, err)
	defer pool.Close()
	var exists bool
	require.NoError(t, pool.QueryRow(t.Context(),
		"SELECT to_regclass('seat_claims_one_live_per_seat') IS NOT NULL").Scan(&exists))
	require.True(t, exists)
}

// A process that hangs in a transaction must not keep seats locked for ever.
func TestPostgresEndsTransactionsThatDoNothing(t *testing.T) {
	pool, err := store.NewPool(t.Context(), testdb.EmptyDatabase(t), 1)
	require.NoError(t, err)
	defer pool.Close()
	require.Equal(t, "10s", testdb.QueryOne[string](t, pool, "SHOW idle_in_transaction_session_timeout"))
}

func TestMigrationsCanBeUndoneAndRedone(t *testing.T) {
	url := testdb.EmptyDatabase(t)
	conn, err := sql.Open("pgx", url)
	require.NoError(t, err)
	defer conn.Close()
	files, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	require.NoError(t, err)

	_, err = provider.Up(t.Context())
	require.NoError(t, err)
	_, err = provider.DownTo(t.Context(), 0)
	require.NoError(t, err)
	_, err = provider.Up(t.Context())
	require.NoError(t, err)
}

// An event from before titles and venues existed keeps its name, place, seats
// and id, also when the migration is undone.
func TestEventsGetATitleAndAVenueWhenTheDatabaseIsUpgraded(t *testing.T) {
	conn, err := sql.Open("pgx", testdb.EmptyDatabase(t))
	require.NoError(t, err)
	defer conn.Close()
	files, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	require.NoError(t, err)
	_, err = provider.UpTo(t.Context(), 2)
	require.NoError(t, err)
	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO events (name, venue, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
		SELECT name, venue, now() + interval '1 day', now(), now(), 100
		FROM (VALUES ('Hamlet', 'Old Mill'), ('hamlet', 'Old Mill'), ('Rain Songs', 'old mill')) e (name, venue)`)
	require.NoError(t, err)

	ids := "SELECT string_agg(id::text, ' ' ORDER BY id) FROM events"
	count := func(query string) (n int) {
		require.NoError(t, conn.QueryRowContext(t.Context(), query).Scan(&n))
		return n
	}
	var before, after string
	require.NoError(t, conn.QueryRowContext(t.Context(), ids).Scan(&before))
	_, err = provider.UpTo(t.Context(), 3)
	require.NoError(t, err)
	require.NoError(t, conn.QueryRowContext(t.Context(), ids).Scan(&after))
	require.Equal(t, before, after)
	require.Equal(t, 2, count(`SELECT count(*) FROM titles`))
	require.Equal(t, 1, count(`SELECT count(*) FROM venues`))
	require.Equal(t, 2, count(`SELECT count(*) FROM events e JOIN titles t ON t.id = e.title_id WHERE lower(t.name) = 'hamlet'`))

	_, err = provider.DownTo(t.Context(), 2)
	require.NoError(t, err)
	require.Equal(t, 2, count(`SELECT count(*) FROM events WHERE lower(name) = 'hamlet' AND lower(venue) = 'old mill'`))
}

func TestFilmsWithOneNameSurviveUndoingTheImport(t *testing.T) {
	conn, err := sql.Open("pgx", testdb.EmptyDatabase(t))
	require.NoError(t, err)
	defer conn.Close()
	files, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	require.NoError(t, err)
	_, err = provider.UpTo(t.Context(), 5)
	require.NoError(t, err)
	_, err = conn.ExecContext(t.Context(), `
		INSERT INTO titles (name, category, tmdb_id, min_age)
		VALUES ('Night Swim', 'movie', NULL, 7), ('Night Swim', 'movie', 1, NULL), ('Night Swim', 'movie', 2, 12)`)
	require.NoError(t, err)
	_, err = provider.DownTo(t.Context(), 4)
	require.NoError(t, err)
	var names string
	require.NoError(t, conn.QueryRowContext(t.Context(), `SELECT string_agg(name, ', ' ORDER BY name) FROM titles`).Scan(&names))
	require.Equal(t, "Night Swim, Night Swim (TMDB 1), Night Swim (TMDB 2)", names)
}

// Seats that were sold before tickets existed get theirs, but not seats whose
// payment isn't finished.
func TestOldBookingsGetTickets(t *testing.T) {
	conn, err := sql.Open("pgx", testdb.EmptyDatabase(t))
	require.NoError(t, err)
	defer conn.Close()
	files, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	require.NoError(t, err)
	_, err = provider.UpTo(t.Context(), 6)
	require.NoError(t, err)
	_, err = conn.ExecContext(t.Context(), `
		WITH title AS (INSERT INTO titles (name, category) VALUES ('Hamlet', 'theatre') RETURNING id),
		venue AS (INSERT INTO venues (name, city) VALUES ('Old Mill', 'Mumbai') RETURNING id),
		event AS (
			INSERT INTO events (title_id, venue_id, starts_at, lobby_opens_at, sale_starts_at, admit_per_minute)
			SELECT title.id, venue.id, now() + interval '1 day', now(), now(), 100 FROM title, venue RETURNING id
		),
		section AS (INSERT INTO sections (event_id, name, price_cents, position) SELECT id, 'Floor', 5000, 1 FROM event RETURNING id, event_id),
		seat AS (
			INSERT INTO seats (event_id, section_id, row_label, seat_number)
			SELECT event_id, id, 'A', n FROM section, generate_series(1, 3) n RETURNING id, seat_number
		),
		buyer AS (INSERT INTO users (email) VALUES ('a@example.com') RETURNING id),
		hold AS (
			INSERT INTO holds (event_id, user_id, status, total_cents, expires_at)
			SELECT event.id, buyer.id, 'booked', 5000, now() FROM event, buyer, generate_series(1, 2) RETURNING *
		),
		booking AS (
			INSERT INTO bookings (hold_id, event_id, user_id, status, total_cents)
			SELECT id, event_id, user_id, (ARRAY['confirmed', 'pending_capture'])[row_number() OVER ()], 5000 FROM hold RETURNING id, status
		)
		INSERT INTO booking_seats (seat_id, booking_id)
		SELECT seat.id, booking.id FROM seat JOIN booking ON (seat.seat_number <= 2) = (booking.status = 'confirmed')`)
	require.NoError(t, err)

	_, err = provider.UpTo(t.Context(), 7)
	require.NoError(t, err)
	var numbers string
	require.NoError(t, conn.QueryRowContext(t.Context(), `
		SELECT string_agg(s.seat_number::text, ' ' ORDER BY s.seat_number) FROM tickets t JOIN seats s ON s.id = t.seat_id`).Scan(&numbers))
	require.Equal(t, "1 2", numbers)
}

// Bookings from before keep their seats. Undoing the change keeps the seats of
// valid bookings, and a seat that was sold twice belongs to the second buyer.
func TestCanceledBookingsSurviveUndoingTheMigration(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 2)
	testdb.SellSeat(t, pool, eventID, seats[0])
	testdb.Exec(t, pool, `UPDATE bookings SET status = 'canceled', canceled_at = now()`)
	testdb.Exec(t, pool, `UPDATE booking_seats SET live = false`)
	testdb.Exec(t, pool, `UPDATE seat_claims SET live = false`)
	testdb.SellSeat(t, pool, eventID, seats[0])
	testdb.SellSeat(t, pool, eventID, seats[1])

	conn, err := sql.Open("pgx", pool.Config().ConnString())
	require.NoError(t, err)
	defer conn.Close()
	files, err := fs.Sub(db.Migrations, "migrations")
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	require.NoError(t, err)
	statuses := func() (s string) {
		require.NoError(t, conn.QueryRowContext(t.Context(), `
			SELECT string_agg(b.status, ' ' ORDER BY bs.seat_id) FROM booking_seats bs JOIN bookings b ON b.id = bs.booking_id`).Scan(&s))
		return s
	}
	_, err = provider.DownTo(t.Context(), 9)
	require.NoError(t, err)
	require.Equal(t, "confirmed confirmed", statuses())
	_, err = provider.Up(t.Context())
	require.NoError(t, err)
	require.Equal(t, "confirmed confirmed", statuses())
}
