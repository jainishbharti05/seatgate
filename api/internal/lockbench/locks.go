//go:build lockbench

package lockbench

import (
	"context"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// Redis runs one script at a time, so each of these is a single step. The value
// of a lock is the id of the hold that has it.
var (
	// takeScript is SET NX PX for several seats: it locks all of them or none.
	// It returns 0 if someone else has one, 1 if the hold had them all already,
	// and 2 if at least one lock is new.
	takeScript = redis.NewScript(`
for _, key in ipairs(KEYS) do
  local owner = redis.call('GET', key)
  if owner and owner ~= ARGV[1] then return 0 end
end
local result = 1
for _, key in ipairs(KEYS) do
  if redis.call('SET', key, ARGV[1], 'NX', 'PX', ARGV[2]) then result = 2 end
end
return result`)

	// extendScript returns 0, and changes nothing, if a lock is gone.
	extendScript = redis.NewScript(`
for _, key in ipairs(KEYS) do
  if redis.call('GET', key) ~= ARGV[1] then return 0 end
end
for _, key in ipairs(KEYS) do redis.call('PEXPIREAT', key, ARGV[2]) end
return 1`)

	// freeScript leaves the locks of others alone.
	freeScript = redis.NewScript(`
for _, key in ipairs(KEYS) do
  if redis.call('GET', key) == ARGV[1] then redis.call('DEL', key) end
end
return 1`)
)

type taken int

const (
	refused taken = iota
	alreadyOurs
	newlyTaken
)

type locks struct{ rdb *redis.Client }

// lockKeys has the event in braces, so all seats of an event are on one node of
// a Redis cluster. A script needs that.
func lockKeys(eventID uuid.UUID, seatIDs []int64) []string {
	keys := make([]string, len(seatIDs))
	for i, id := range seatIDs {
		keys[i] = "lock:{" + eventID.String() + "}:" + strconv.FormatInt(id, 10)
	}
	return keys
}

func (l locks) take(ctx context.Context, eventID, holdID uuid.UUID, seatIDs []int64, lifetime time.Duration) (taken, error) {
	n, err := takeScript.Run(ctx, l.rdb, lockKeys(eventID, seatIDs), holdID.String(), lifetime.Milliseconds()).Int()
	return taken(n), unavailable(err)
}

func (l locks) extend(ctx context.Context, eventID, holdID uuid.UUID, seatIDs []int64, until time.Time) (ours bool, err error) {
	n, err := extendScript.Run(ctx, l.rdb, lockKeys(eventID, seatIDs), holdID.String(), until.UnixMilli()).Int()
	return n == 1, unavailable(err)
}

func (l locks) free(ctx context.Context, eventID, holdID uuid.UUID, seatIDs []int64) error {
	return unavailable(freeScript.Run(ctx, l.rdb, lockKeys(eventID, seatIDs), holdID.String()).Err())
}

// locked says for each seat whether anyone has its lock.
func (l locks) locked(ctx context.Context, eventID uuid.UUID, seatIDs []int64) ([]bool, error) {
	if len(seatIDs) == 0 {
		return nil, nil
	}
	owners, err := l.rdb.MGet(ctx, lockKeys(eventID, seatIDs)...).Result()
	if err != nil {
		return nil, unavailable(err)
	}
	locked := make([]bool, len(owners))
	for i, owner := range owners {
		locked[i] = owner != nil
	}
	return locked, nil
}

// unavailable makes the api answer 503, as it does for the waiting room.
func unavailable(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("seat locks: %w: %w", waitroom.ErrUnavailable, err)
}
