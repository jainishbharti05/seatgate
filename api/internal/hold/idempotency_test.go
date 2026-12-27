package hold_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func TestSameKeyInParallelGivesOneHold(t *testing.T) {
	const requests = 50
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 2)
	user := newUser(t, pool)
	holds := hold.NewService(pool)

	results := make([]hold.Hold, requests)
	var firsts atomic.Int64
	var g errgroup.Group
	for i := range requests {
		g.Go(func() error {
			h, replayed, err := holds.CreateOnce(t.Context(), "one-click", eventID, user, seats)
			if !replayed {
				firsts.Add(1)
			}
			results[i] = h
			return err
		})
	}
	require.NoError(t, g.Wait())
	require.EqualValues(t, 1, firsts.Load())
	for _, h := range results {
		require.Equal(t, results[0], h)
	}
	require.Equal(t, 1, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM holds WHERE event_id = $1`, eventID))
}

func TestReplayReturnsTheFirstResponseEvenAfterTheHoldEnded(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 2)
	user := newUser(t, pool)
	holds := hold.NewService(pool)
	first, _, err := holds.CreateOnce(t.Context(), "first-key", eventID, user, seats)
	require.NoError(t, err)
	require.NoError(t, holds.Release(t.Context(), user, first.ID))

	slices.Reverse(seats) // the order of the seats doesn't make it another request
	again, replayed, err := holds.CreateOnce(t.Context(), "first-key", eventID, user, seats)
	require.NoError(t, err)
	require.True(t, replayed)
	require.Equal(t, first, again)
}

func TestKeyBelongsToOneRequestOfOneUser(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 3)
	otherEventID, _ := newEvent(t, pool, 300, 1)
	user := newUser(t, pool)
	holds := hold.NewService(pool)
	_, _, err := holds.CreateOnce(t.Context(), "shared-key", eventID, user, seats[:1])
	require.NoError(t, err)

	_, _, err = holds.CreateOnce(t.Context(), "shared-key", eventID, user, seats[1:])
	require.ErrorIs(t, err, idempotency.ErrKeyReused)
	_, _, err = holds.CreateOnce(t.Context(), "shared-key", otherEventID, user, seats[:1])
	require.ErrorIs(t, err, idempotency.ErrKeyReused)

	_, replayed, err := holds.CreateOnce(t.Context(), "shared-key", eventID, newUser(t, pool), seats[1:])
	require.NoError(t, err)
	require.False(t, replayed)
}

func TestRefusedRequestDoesNotKeepItsKey(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 1)
	other, user := newUser(t, pool), newUser(t, pool)
	holds := hold.NewService(pool)
	taken, err := holds.Create(t.Context(), eventID, other, seats)
	require.NoError(t, err)

	_, _, err = holds.CreateOnce(t.Context(), "retry-key", eventID, user, seats)
	require.ErrorIs(t, err, hold.ErrSeatsUnavailable)
	require.NoError(t, holds.Release(t.Context(), other, taken.ID))
	_, replayed, err := holds.CreateOnce(t.Context(), "retry-key", eventID, user, seats)
	require.NoError(t, err)
	require.False(t, replayed)
}

func TestKeysAreForgottenAfterADay(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, seats := newEvent(t, pool, 300, 2)
	holds := hold.NewService(pool)
	for i, key := range []string{"old-key-1", "new-key-1"} {
		_, _, err := holds.CreateOnce(t.Context(), key, eventID, newUser(t, pool), seats[i:i+1])
		require.NoError(t, err)
	}
	testdb.Exec(t, pool, `UPDATE idempotency_keys SET created_at = now() - interval '25 hours' WHERE key = 'old-key-1'`)

	deleted, err := idempotency.DeleteOld(t.Context(), pool)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	require.Equal(t, "new-key-1", testdb.QueryOne[string](t, pool, `SELECT key FROM idempotency_keys`))
}

func TestGetShowsAHoldToItsOwner(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 2)
	user := newUser(t, pool)
	holds := hold.NewService(pool)
	created, err := holds.Create(t.Context(), eventID, user, seats)
	require.NoError(t, err)

	got, err := holds.Get(t.Context(), user, created.ID)
	require.NoError(t, err)
	require.Equal(t, created, got)

	_, err = holds.Get(t.Context(), newUser(t, pool), created.ID)
	require.ErrorIs(t, err, hold.ErrNotFound)

	expire(t, pool, created.ID) // but no sweep
	got, err = holds.Get(t.Context(), user, created.ID)
	require.NoError(t, err)
	require.Equal(t, "expired", got.Status)
	require.Equal(t, seats, got.SeatIDs)
}

func TestSecondHoldNamesTheFirst(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 2)
	user := newUser(t, pool)
	holds := hold.NewService(pool)
	first, err := holds.Create(t.Context(), eventID, user, seats[:1])
	require.NoError(t, err)

	_, err = holds.Create(t.Context(), eventID, user, seats[1:])
	require.ErrorIs(t, err, hold.ErrHoldExists)
	var exists *hold.ExistsError
	require.True(t, errors.As(err, &exists))
	require.Equal(t, first.ID, exists.HoldID)
}

func TestHoldForADeletedUser(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := newEvent(t, pool, 300, 1)
	_, _, err := hold.NewService(pool).CreateOnce(t.Context(), "ghost-key", eventID, uuid.New(), seats)
	require.ErrorIs(t, err, idempotency.ErrUnknownUser)
}
