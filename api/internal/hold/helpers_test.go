package hold_test

import (
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

const seatPrice = testdb.SeatPrice

// newEvent creates an event with one row of seats and returns the seat ids.
func newEvent(t *testing.T, pool *pgxpool.Pool, holdSeconds, seats int) (uuid.UUID, []int64) {
	t.Helper()
	return testdb.NewEvent(t, pool, holdSeconds, 600, seats)
}

func newUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	return testdb.NewUsers(t, pool, 1)[0]
}

// expire moves a hold's expiry into the past, so tests don't have to wait.
func expire(t *testing.T, pool *pgxpool.Pool, holdID uuid.UUID) {
	t.Helper()
	testdb.Exec(t, pool, `UPDATE holds SET expires_at = now() - interval '1 second' WHERE id = $1`, holdID)
}

func requireStatus(t *testing.T, pool *pgxpool.Pool, holdID uuid.UUID, want string) {
	t.Helper()
	require.Equal(t, want, testdb.QueryOne[string](t, pool, `SELECT status FROM holds WHERE id = $1`, holdID))
}
