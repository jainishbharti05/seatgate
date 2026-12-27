// Package testdb gives tests a real Postgres and Redis in containers. Only tests import it.
package testdb

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// Image matches the version in deploy/compose.yaml.
const image = "postgres:18-alpine"

// start runs once per test binary, and Go builds one test binary per package.
// The testcontainers reaper removes the container when the tests end.
var start = sync.OnceValues(func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := postgres.Run(ctx, image,
		postgres.WithDatabase("seatgate"),
		postgres.WithUsername("seatgate"),
		postgres.WithPassword("seatgate"),
		postgres.BasicWaitStrategies())
	if err != nil {
		return "", err
	}
	return c.ConnectionString(ctx, "sslmode=disable")
})

var migrate = sync.OnceValue(func() error {
	url, err := start()
	if err != nil {
		return err
	}
	return store.Migrate(context.Background(), url, slog.New(slog.NewTextHandler(io.Discard, nil)))
})

// Pool connects to the package's migrated database. Tests share it, so each
// test should create its own event.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	require.NoError(t, migrate())
	url, err := start()
	require.NoError(t, err)
	pool, err := store.NewPool(t.Context(), url, 20)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

// OwnPool connects to a new migrated database that no other test uses. It is
// for tests that sweep, audit or change the schema of the whole database.
func OwnPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := EmptyDatabase(t)
	require.NoError(t, store.Migrate(t.Context(), url, slog.New(slog.DiscardHandler)))
	pool, err := store.NewPool(t.Context(), url, 20)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

// EmptyDatabase creates a database without any tables and returns its URL.
func EmptyDatabase(t *testing.T) string {
	t.Helper()
	url, err := start()
	require.NoError(t, err)
	conn, err := pgx.Connect(t.Context(), url)
	require.NoError(t, err)
	defer conn.Close(context.Background())
	name := "test_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	_, err = conn.Exec(t.Context(), "CREATE DATABASE "+name)
	require.NoError(t, err)
	return strings.Replace(url, "/seatgate?", "/"+name+"?", 1)
}
