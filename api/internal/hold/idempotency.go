package hold

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http"
	"slices"
	"uuid"

	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// CreateOnce is Create for clients that may send the same request twice. A
// repeated key returns the first result, with replayed set to true. A refused
// request doesn't keep its key, so repeating it tries again.
func (s *Service) CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h Hold, replayed bool, err error) {
	seatIDs, err = sortedSeats(seatIDs)
	if err != nil {
		return Hold{}, false, err
	}
	h, replayed, err = idempotency.Do(ctx, s.pool, idempotency.Request{
		UserID: userID, Key: key, Endpoint: "create_hold", Hash: hashCreate(eventID, seatIDs), Status: http.StatusCreated,
	}, func(q *store.Queries) (Hold, error) {
		return create(ctx, q, eventID, userID, seatIDs)
	})
	if err != nil {
		return Hold{}, false, fmt.Errorf("create hold: %w", err)
	}
	return h, replayed, nil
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
