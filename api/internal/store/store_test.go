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
