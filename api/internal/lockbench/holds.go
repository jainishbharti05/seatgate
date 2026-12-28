//go:build lockbench

package lockbench

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// payersGrace is how long an unfinished payment can still win after its lock
// has ended. If Postgres ended the hold in the same second as Redis the lock,
// it would be deciding who owns the seat, and that is the other design.
const payersGrace = 30 * time.Second

const freeTimeout = 2 * time.Second

// Holds does what hold.Service does, with locks in Redis.
type Holds struct {
	*hold.Service // only to read holds and to end them
	pool          *pgxpool.Pool
	queries       *store.Queries
	locks         locks
	events        sync.Map // of *rules by event id
}

func NewHolds(pool *pgxpool.Pool, rdb *redis.Client) *Holds {
	return &Holds{Service: hold.NewService(pool), pool: pool, queries: store.New(pool), locks: locks{rdb}}
}

// rules are what a hold needs to know about an event. They never change, so
// each process reads them once.
type rules struct {
	lifetime time.Duration
	maxSeats int
	perUser  int
	prices   map[int64]int64 // cents by seat id
}

func (s *Holds) rules(ctx context.Context, eventID uuid.UUID) (*rules, error) {
	if known, ok := s.events.Load(eventID); ok {
		return known.(*rules), nil
	}
	row, err := s.queries.HoldRules(ctx, eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, hold.ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}
	r := &rules{time.Duration(row.HoldSeconds) * time.Second, int(row.MaxSeatsPerHold), int(row.MaxSeatsPerUser), map[int64]int64{}}
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, sec.price_cents FROM seats s JOIN sections sec ON sec.id = s.section_id
		WHERE s.event_id = $1`, eventID)
	if err != nil {
		return nil, err
	}
	var id, cents int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &cents}, func() error {
		r.prices[id] = cents
		return nil
	}); err != nil {
		return nil, err
	}
	s.events.Store(eventID, r)
	return r, nil
}

// CreateOnce takes the locks first, so a request for a seat that someone else
// has never reaches Postgres. That is what this design is good at.
func (s *Holds) CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h hold.Hold, replayed bool, err error) {
	seatIDs = slices.Sorted(slices.Values(seatIDs))
	if len(seatIDs) == 0 || len(slices.Compact(slices.Clone(seatIDs))) != len(seatIDs) {
		return hold.Hold{}, false, hold.ErrInvalidSeats
	}
	r, err := s.rules(ctx, eventID)
	if err != nil {
		return hold.Hold{}, false, fmt.Errorf("read event: %w", err)
	}
	if len(seatIDs) > r.maxSeats {
		return hold.Hold{}, false, hold.ErrTooManySeats
	}
	var total int64
	for _, id := range seatIDs {
		cents, ok := r.prices[id]
		if !ok {
			return hold.Hold{}, false, hold.ErrUnknownSeat
		}
		total += cents
	}

	// The id follows from the key, so a repeated request finds its own locks.
	hash := sha256.Sum256(fmt.Appendf(nil, "%s %s", userID, key))
	holdID := uuid.UUID(hash[:16])
	got, err := s.locks.take(ctx, eventID, holdID, seatIDs, r.lifetime)
	if err != nil {
		return hold.Hold{}, false, err
	}
	if got == refused {
		return hold.Hold{}, false, hold.ErrSeatsUnavailable
	}
	defer func() {
		// Also after a replay, because then the hold may have ended long ago.
		if got == newlyTaken && (err != nil || replayed) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), freeTimeout)
			defer cancel()
			_ = s.locks.free(ctx, eventID, holdID, seatIDs) // or else they end by themselves
		}
	}()

	request := sha256.Sum256(fmt.Appendf(nil, "%s %v", eventID, seatIDs))
	h, replayed, err = idempotency.DoTx(ctx, s.pool, idempotency.Request{
		UserID: userID, Key: key, Endpoint: "create_hold", Hash: request[:], Status: http.StatusCreated,
	}, func(tx pgx.Tx) (hold.Hold, error) {
		expiresAt, err := record(ctx, tx, holdID, eventID, userID, seatIDs, total, r)
		return hold.Hold{
			ID: holdID, EventID: eventID, Status: "active", SeatIDs: seatIDs,
			TotalCents: total, Currency: "usd", ExpiresAt: expiresAt.UTC(),
		}, err
	})
	if err != nil {
		return hold.Hold{}, false, fmt.Errorf("create hold: %w", err)
	}
	return h, replayed, nil
}

// record writes the rows that payments need. The locks were taken before, so
// the seats that it finds unsold can only be sold by this hold, for as long as
// the locks last.
func record(ctx context.Context, tx pgx.Tx, holdID, eventID, userID uuid.UUID, seatIDs []int64, cents int64, r *rules) (expiresAt time.Time, err error) {
	var sold bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM booking_seats WHERE live AND seat_id = ANY($1::bigint[]))`, seatIDs).Scan(&sold)
	if err != nil {
		return time.Time{}, err
	}
	if sold {
		return time.Time{}, hold.ErrSeatsUnavailable
	}
	q := store.New(tx)
	// Only this user's own. No seats are given, so it leaves others alone.
	_, err = q.ExpireStaleHoldsForRequest(ctx, store.ExpireStaleHoldsForRequestParams{
		SeatIds: []int64{}, EventID: eventID, UserID: userID,
	})
	if err != nil {
		return time.Time{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO holds (id, event_id, user_id, total_cents, expires_at)
		VALUES ($1, $2, $3, $4, now() + make_interval(secs => $5))
		ON CONFLICT (event_id, user_id) WHERE status IN ('active', 'paying') DO NOTHING
		RETURNING expires_at`, holdID, eventID, userID, cents, r.lifetime.Seconds()).Scan(&expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		openID, err := q.OpenHoldID(ctx, store.OpenHoldIDParams{EventID: eventID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, hold.ErrHoldExists // it ended in the last instant
		}
		if err != nil {
			return time.Time{}, err
		}
		return time.Time{}, &hold.ExistsError{HoldID: openID}
	}
	if err != nil {
		return time.Time{}, err
	}
	if err := hold.CheckSeatLimit(ctx, q, eventID, userID, len(seatIDs), r.perUser); err != nil {
		return time.Time{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO seat_claims (hold_id, seat_id) SELECT $1, unnest($2::bigint[])`, holdID, seatIDs)
	return expiresAt, err
}

// Release ends the hold in Postgres first. If Redis then fails, the locks end
// by themselves.
func (s *Holds) Release(ctx context.Context, userID, holdID uuid.UUID) error {
	if err := s.Service.Release(ctx, userID, holdID); err != nil {
		return err
	}
	h, err := s.Get(ctx, userID, holdID)
	if err != nil {
		return err
	}
	return s.locks.free(ctx, h.EventID, h.ID, h.SeatIDs)
}

// Sweep replaces hold.Service.Sweep. The seats of an expired hold are free
// already, because the locks have ended. This only finishes the rows.
func (s *Holds) Sweep(ctx context.Context) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `
		WITH stale AS (
			SELECT id FROM holds
			WHERE status IN ('active', 'paying')
			  AND expires_at + CASE status WHEN 'paying' THEN make_interval(secs => $1) ELSE interval '0' END <= now()
			FOR UPDATE SKIP LOCKED
		), expired AS (
			UPDATE holds h SET status = 'expired', closed_at = now()
			FROM stale WHERE h.id = stale.id RETURNING h.id
		), freed AS (
			UPDATE seat_claims c SET live = false
			FROM expired e WHERE c.hold_id = e.id
		), cancel AS (
			UPDATE payments p SET status = 'cancel_pending', next_attempt_at = now(), updated_at = now()
			FROM expired e WHERE p.hold_id = e.id AND p.status IN ('creating', 'requires_payment')
		)
		SELECT count(*) FROM expired`, payersGrace.Seconds()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("sweep expired holds: %w", err)
	}
	return n, nil
}

// SeatStates is what the live seat map shows: a seat is held while it has a
// lock. With EventExists it makes Holds a seatmap.Source.
func (s *Holds) SeatStates(ctx context.Context, eventID uuid.UUID) ([]store.SeatStatesRow, error) {
	r, err := s.rules(ctx, eventID)
	if errors.Is(err, hold.ErrEventNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seatIDs := slices.Sorted(maps.Keys(r.prices))
	// The locks first. A seat that is sold in between then shows as sold.
	locked, err := s.locks.locked(ctx, eventID, seatIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT seat_id FROM booking_seats WHERE live AND seat_id = ANY($1::bigint[])`, seatIDs)
	if err != nil {
		return nil, err
	}
	soldIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	sold := map[int64]bool{}
	for _, id := range soldIDs {
		sold[id] = true
	}
	states := make([]store.SeatStatesRow, len(seatIDs))
	for i, id := range seatIDs {
		state := "available"
		if sold[id] {
			state = "sold"
		} else if locked[i] {
			state = "held"
		}
		states[i] = store.SeatStatesRow{SeatID: id, State: state}
	}
	return states, nil
}

func (s *Holds) EventExists(ctx context.Context, eventID uuid.UUID) (bool, error) {
	return s.queries.EventExists(ctx, eventID)
}

// Payments extends the locks when someone starts to pay. The rest of a payment
// is the real code.
type Payments struct {
	payments *payment.Service
	holds    *Holds
}

func NewPayments(payments *payment.Service, holds *Holds) *Payments {
	return &Payments{payments, holds}
}

func (p *Payments) Checkout(ctx context.Context, key string, userID, holdID uuid.UUID) (c payment.Checkout, replayed bool, err error) {
	c, replayed, err = p.payments.Checkout(ctx, key, userID, holdID)
	if err != nil {
		return c, replayed, err
	}
	h, err := p.holds.Get(ctx, userID, holdID)
	if err != nil {
		return payment.Checkout{}, false, err
	}
	ours, err := p.holds.locks.extend(ctx, h.EventID, h.ID, h.SeatIDs, c.ExpiresAt)
	if err != nil {
		return payment.Checkout{}, false, err
	}
	if !ours {
		// The locks were lost, so someone else may have the seats by now.
		if err := p.holds.Release(ctx, userID, holdID); err != nil {
			return payment.Checkout{}, false, err
		}
		return payment.Checkout{}, false, payment.ErrHoldEnded
	}
	return c, replayed, nil
}
