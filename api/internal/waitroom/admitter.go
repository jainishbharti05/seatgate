package waitroom

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// Admitter lets people in from the front of every queue. The worker runs it,
// and several workers together still keep to the rate.
type Admitter struct {
	rdb     *redis.Client
	queries *store.Queries
}

func NewAdmitter(rdb *redis.Client, pool *pgxpool.Pool) *Admitter {
	return &Admitter{rdb: rdb, queries: store.New(pool)}
}

// Admit lets in as many people as the rate of each event allows by now. It
// reads the rates from Postgres every time, so a change works at once, and
// nobody is sent to a shop that can't sell because Postgres is down.
func (a *Admitter) Admit(ctx context.Context) error {
	events, err := a.queries.OpenQueues(ctx)
	if err != nil {
		return fmt.Errorf("read open queues: %w", err)
	}
	var errs []error // one broken queue must not stop the others
	for _, e := range events {
		err := admitScript.Run(ctx, a.rdb, keys(e.ID), e.SaleStartsAt.UnixMilli(), e.AdmitPerMinute,
			admissionLifetime.Milliseconds(), absentAfter.Milliseconds(), admitLimit).Err()
		if err != nil {
			errs = append(errs, fmt.Errorf("admit people to event %s: %w", e.ID, unavailable(err)))
		}
	}
	return errors.Join(errs...)
}

// SetExpiry makes Redis delete each queue some time after its event.
func (a *Admitter) SetExpiry(ctx context.Context) error {
	events, err := a.queries.OpenQueues(ctx)
	if err != nil {
		return fmt.Errorf("read open queues: %w", err)
	}
	_, err = a.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for _, e := range events {
			// Not the pause, the last key. It has to end after seconds.
			k := keys(e.ID)
			for _, key := range k[:len(k)-1] {
				p.ExpireAt(ctx, key, e.StartsAt.Add(keepQueue))
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("set expiry of queues: %w", unavailable(err))
	}
	return nil
}
