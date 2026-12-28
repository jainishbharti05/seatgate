// Package idempotency makes it safe for a client to send the same request
// twice. Each key is stored in the transaction that does the work, so there is
// never a key without a result or the other way around.
package idempotency

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

var (
	// ErrKeyReused means that the key belongs to a different request.
	ErrKeyReused   = errors.New("the idempotency key was used for a different request")
	ErrUnknownUser = errors.New("the user does not exist")
)

const foreignKeyViolation = "23503" // a Postgres error code

// Request identifies what a client asked for.
type Request struct {
	UserID   uuid.UUID
	Key      string
	Endpoint string
	Hash     []byte // of everything that makes two requests different
	Status   int32  // the HTTP status of a success
}

// Do runs work in a transaction and stores its result under the key. If the key
// was used before, it returns that first result instead, with replayed set to
// true. If work fails, nothing is kept and repeating the request tries again.
//
// T is a type parameter: Do works with any result that can be stored as JSON.
func Do[T any](ctx context.Context, pool *pgxpool.Pool, r Request, work func(*store.Queries) (T, error)) (result T, replayed bool, err error) {
	return DoTx(ctx, pool, r, func(tx pgx.Tx) (T, error) { return work(store.New(tx)) })
}

// DoTx is Do for work that has SQL of its own.
func DoTx[T any](ctx context.Context, pool *pgxpool.Pool, r Request, work func(pgx.Tx) (T, error)) (result T, replayed bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		claimed, err := q.ClaimIdempotencyKey(ctx, store.ClaimIdempotencyKeyParams{
			UserID: r.UserID, Key: r.Key, Endpoint: r.Endpoint, RequestHash: r.Hash,
		})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
			return ErrUnknownUser
		}
		if err != nil {
			return err
		}
		if claimed == 0 {
			replayed = true
			result, err = stored[T](ctx, q, r)
			return err
		}

		result, err = work(tx)
		if err != nil {
			return err
		}
		body, err := json.Marshal(result)
		if err != nil {
			return err
		}
		return q.StoreIdempotentResponse(ctx, store.StoreIdempotentResponseParams{
			UserID: r.UserID, Key: r.Key, ResponseStatus: &r.Status, ResponseBody: body,
		})
	})
	if err != nil {
		var none T
		return none, false, err
	}
	return result, replayed, nil
}

func stored[T any](ctx context.Context, q *store.Queries, r Request) (T, error) {
	var result T
	row, err := q.IdempotentResponse(ctx, store.IdempotentResponseParams{UserID: r.UserID, Key: r.Key})
	if err != nil {
		return result, err
	}
	if row.Endpoint != r.Endpoint || !bytes.Equal(row.RequestHash, r.Hash) {
		return result, ErrKeyReused
	}
	if err := json.Unmarshal(row.ResponseBody, &result); err != nil {
		return result, fmt.Errorf("stored response: %w", err)
	}
	return result, nil
}

// DeleteOld forgets keys after 24 hours and returns how many it deleted.
func DeleteOld(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	n, err := store.New(pool).DeleteOldIdempotencyKeys(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete old idempotency keys: %w", err)
	}
	return n, nil
}
