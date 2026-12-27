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
