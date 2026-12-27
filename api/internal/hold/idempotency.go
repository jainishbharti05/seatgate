package hold

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// ErrKeyReused means that the idempotency key belongs to a different request.
var ErrKeyReused = errors.New("the idempotency key was used for a different request")

const createEndpoint = "create_hold"

// CreateOnce is Create for clients that may send the same request twice. A
// repeated key returns the first result, with replayed set to true. A refused
// request doesn't keep its key, so repeating it tries again.
func (s *Service) CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h Hold, replayed bool, err error) {
	seatIDs, err = sortedSeats(seatIDs)
	if err != nil {
		return Hold{}, false, err
	}
	hash := hashCreate(eventID, seatIDs)

	// The key and the hold are saved in one transaction, so there is never a
	// key without a hold or the other way around.
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		claimed, err := q.ClaimIdempotencyKey(ctx, store.ClaimIdempotencyKeyParams{
			UserID: userID, Key: key, Endpoint: createEndpoint, RequestHash: hash,
		})
		if isForeignKeyViolation(err) {
			return ErrUnknownUser
		}
		if err != nil {
			return err
		}
		if claimed == 0 {
			replayed = true
			h, err = storedHold(ctx, q, userID, key, hash)
			return err
		}

		h, err = create(ctx, q, eventID, userID, seatIDs)
		if err != nil {
			return err
		}
		body, err := json.Marshal(h)
		if err != nil {
			return err
		}
		status := int32(http.StatusCreated)
		return q.StoreIdempotentResponse(ctx, store.StoreIdempotentResponseParams{
			UserID: userID, Key: key, ResponseStatus: &status, ResponseBody: body,
		})
	})
	if err != nil {
		return Hold{}, false, fmt.Errorf("create hold: %w", err)
	}
	return h, replayed, nil
}

func storedHold(ctx context.Context, q *store.Queries, userID uuid.UUID, key string, hash []byte) (Hold, error) {
	stored, err := q.IdempotentResponse(ctx, store.IdempotentResponseParams{UserID: userID, Key: key})
	if err != nil {
		return Hold{}, err
	}
	if stored.Endpoint != createEndpoint || !slices.Equal(stored.RequestHash, hash) {
		return Hold{}, ErrKeyReused
	}
	var h Hold
	if err := json.Unmarshal(stored.ResponseBody, &h); err != nil {
		return Hold{}, fmt.Errorf("stored response: %w", err)
	}
	return h, nil
}

// hashCreate identifies a request. seatIDs must be sorted.
func hashCreate(eventID uuid.UUID, seatIDs []int64) []byte {
	request := slices.Clone(eventID[:])
	for _, id := range seatIDs {
		request = binary.BigEndian.AppendUint64(request, uint64(id))
	}
	sum := sha256.Sum256(request)
	return sum[:]
}

// DeleteOldKeys forgets keys after 24 hours and returns how many it deleted.
func (s *Service) DeleteOldKeys(ctx context.Context) (int64, error) {
	n, err := s.queries.DeleteOldIdempotencyKeys(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete old idempotency keys: %w", err)
	}
	return n, nil
}
