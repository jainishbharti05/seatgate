// Package hold reserves seats for a few minutes while someone decides and pays.
// Postgres decides who gets a seat. docs/DATA_MODEL.md explains each statement
// and why it is safe when many requests run at once.
package hold

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// Refusals that a caller can expect. Check for them with errors.Is.
var (
	ErrEventNotFound    = errors.New("event not found")
	ErrInvalidSeats     = errors.New("seat ids are empty or repeated")
	ErrTooManySeats     = errors.New("more seats than the event allows in one hold")
	ErrUnknownSeat      = errors.New("the event has no such seat")
	ErrSeatsUnavailable = errors.New("at least one seat is taken")
	ErrHoldExists       = errors.New("the user already has an open hold for this event")
	ErrSeatLimit        = errors.New("more seats than the event allows for one person")
	ErrNotFound         = errors.New("hold not found")
	ErrAlreadyBooked    = errors.New("the hold is already booked")
)

const (
	statusBooked = "booked"

	// sweepBatch keeps each sweep transaction short, so it holds few locks.
	sweepBatch = 500

	// A Postgres error code.
	lockNotAvailable = "55P03" // a failed NOWAIT

	currency = "usd" // a constraint on events allows nothing else
)

// ExistsError is an ErrHoldExists that says which hold is in the way.
type ExistsError struct{ HoldID uuid.UUID }

func (e *ExistsError) Error() string { return ErrHoldExists.Error() }
func (e *ExistsError) Unwrap() error { return ErrHoldExists }

// LimitError is an ErrSeatLimit with the numbers behind it.
type LimitError struct {
	Limit  int // seats per person for this event
	Booked int // those that the user has already
}

func (e *LimitError) Error() string { return ErrSeatLimit.Error() }
func (e *LimitError) Unwrap() error { return ErrSeatLimit }

// Hold is a set of seats reserved for one user until ExpiresAt. It is the Hold
// schema in docs/openapi.yaml.
type Hold struct {
	ID         uuid.UUID `json:"id"`
	EventID    uuid.UUID `json:"event_id"`
	Status     string    `json:"status"` // active, paying, booked, released or expired
	SeatIDs    []int64   `json:"seat_ids"`
	TotalCents int64     `json:"total_cents"`
	Currency   string    `json:"currency"`
	ExpiresAt  time.Time `json:"expires_at"`
	Booking    *Booking  `json:"booking,omitempty"` // once the card is authorized
}

// Booking says how far the purchase of a hold is. Only "confirmed" means that
// the user has the seats.
type Booking struct {
	ID     uuid.UUID `json:"id"`
	Status string    `json:"status"` // pending_capture, confirmed or capture_failed
}

type Service struct {
	pool    *pgxpool.Pool
	queries *store.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, queries: store.New(pool)}
}

// Create holds all the given seats for the user, or none of them.
func (s *Service) Create(ctx context.Context, eventID, userID uuid.UUID, seatIDs []int64) (Hold, error) {
	seatIDs, err := sortedSeats(seatIDs)
	if err != nil {
		return Hold{}, err
	}

	var h Hold
	// BeginFunc commits if the function returns nil and rolls back otherwise.
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		h, err = create(ctx, s.queries.WithTx(tx), eventID, userID, seatIDs)
		return err
	})
	if err != nil {
		return Hold{}, fmt.Errorf("create hold: %w", err)
	}
	return h, nil
}

// sortedSeats returns a sorted copy, so the caller's slice stays as it was.
func sortedSeats(seatIDs []int64) ([]int64, error) {
	seatIDs = slices.Sorted(slices.Values(seatIDs))
	if len(seatIDs) == 0 || len(slices.Compact(slices.Clone(seatIDs))) != len(seatIDs) {
		return nil, ErrInvalidSeats
	}
	return seatIDs, nil
}

func create(ctx context.Context, q *store.Queries, eventID, userID uuid.UUID, seatIDs []int64) (Hold, error) {
	rules, err := q.HoldRules(ctx, eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrEventNotFound
	}
	if err != nil {
		return Hold{}, err
	}
	if len(seatIDs) > int(rules.MaxSeatsPerHold) {
		return Hold{}, ErrTooManySeats
	}

	// In a rush most requests are for seats that are already gone, so turn
	// those away before taking any lock.
	taken, err := q.CountTakenSeats(ctx, seatIDs)
	if err != nil {
		return Hold{}, err
	}
	if taken > 0 {
		return Hold{}, ErrSeatsUnavailable
	}

	seats, err := q.LockSeats(ctx, store.LockSeatsParams{EventID: eventID, SeatIds: seatIDs})
	if isLockNotAvailable(err) {
		return Hold{}, ErrSeatsUnavailable
	}
	if err != nil {
		return Hold{}, err
	}
	if len(seats) != len(seatIDs) {
		return Hold{}, ErrUnknownSeat
	}
	var total int64
	for _, seat := range seats {
		total += seat.PriceCents
	}

	_, err = q.ExpireStaleHoldsForRequest(ctx, store.ExpireStaleHoldsForRequestParams{
		SeatIds: seatIDs, EventID: eventID, UserID: userID,
	})
	if err != nil {
		return Hold{}, err
	}
	created, err := q.InsertHold(ctx, store.InsertHoldParams{
		EventID: eventID, UserID: userID, TotalCents: total, HoldSeconds: rules.HoldSeconds,
	})
	if err != nil {
		return Hold{}, err
	}
	if len(created) == 0 {
		openID, err := q.OpenHoldID(ctx, store.OpenHoldIDParams{EventID: eventID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return Hold{}, ErrHoldExists // it ended in the last instant
		}
		if err != nil {
			return Hold{}, err
		}
		return Hold{}, &ExistsError{HoldID: openID}
	}

	if err := CheckSeatLimit(ctx, q, eventID, userID, len(seatIDs), int(rules.MaxSeatsPerUser)); err != nil {
		return Hold{}, err
	}

	// The unique index on live claims has the last word. If someone else owns
	// a seat, fewer rows are inserted and the whole transaction is undone.
	claimed, err := q.InsertSeatClaims(ctx, store.InsertSeatClaimsParams{HoldID: created[0].ID, SeatIds: seatIDs})
	if err != nil {
		return Hold{}, err
	}
	if claimed != int64(len(seatIDs)) {
		return Hold{}, ErrSeatsUnavailable
	}
	return Hold{
		ID:         created[0].ID,
		EventID:    eventID,
		Status:     created[0].Status,
		SeatIDs:    seatIDs,
		TotalCents: total,
		Currency:   currency,
		ExpiresAt:  created[0].ExpiresAt.UTC(),
	}, nil
}

// CheckSeatLimit returns a LimitError if the user would have more than limit seats
// for the event. The caller must have inserted the user's hold in the same
// transaction. That waits for a payment which is just turning the hold before into
// a booking, and only one hold per user can be open, so nothing is missed.
func CheckSeatLimit(ctx context.Context, q *store.Queries, eventID, userID uuid.UUID, seats, limit int) error {
	booked, err := q.CountBookedSeats(ctx, store.CountBookedSeatsParams{UserID: userID, EventID: eventID})
	if err != nil {
		return err
	}
	if int(booked)+seats > limit {
		return &LimitError{Limit: limit, Booked: int(booked)}
	}
	return nil
}

// Get returns one of the user's own holds, whether it is open or has ended.
func (s *Service) Get(ctx context.Context, userID, holdID uuid.UUID) (Hold, error) {
	row, err := s.queries.GetHold(ctx, store.GetHoldParams{HoldID: holdID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrNotFound
	}
	if err != nil {
		return Hold{}, fmt.Errorf("read hold: %w", err)
	}
	h := Hold{
		ID:         row.ID,
		EventID:    row.EventID,
		Status:     row.Status,
		SeatIDs:    row.SeatIds,
		TotalCents: row.TotalCents,
		Currency:   currency,
		ExpiresAt:  row.ExpiresAt.UTC(),
	}
	if row.BookingID != nil {
		h.Booking = &Booking{ID: *row.BookingID, Status: *row.BookingStatus}
	}
	return h, nil
}

// Release ends the user's hold and frees its seats. Releasing a hold that has
// already ended does nothing.
func (s *Service) Release(ctx context.Context, userID, holdID uuid.UUID) error {
	released, err := s.queries.ReleaseHold(ctx, store.ReleaseHoldParams{HoldID: holdID, UserID: userID})
	if err != nil {
		return fmt.Errorf("release hold: %w", err)
	}
	if released > 0 {
		return nil
	}
	// The hold was not open. An ended hold never changes again, so reading its
	// status in a second statement is safe.
	status, err := s.queries.HoldStatus(ctx, store.HoldStatusParams{HoldID: holdID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("read hold status: %w", err)
	}
	if status == statusBooked {
		return ErrAlreadyBooked
	}
	return nil
}

// Sweep ends every expired hold and returns how many it ended. Selling does not
// depend on it, because Create ends expired holds that are in its way.
func (s *Service) Sweep(ctx context.Context) (int64, error) {
	var total int64
	for {
		n, err := s.queries.SweepExpiredHolds(ctx, sweepBatch)
		if err != nil {
			return total, fmt.Errorf("sweep expired holds: %w", err)
		}
		total += n
		if n < sweepBatch {
			return total, nil
		}
	}
}

func isLockNotAvailable(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == lockNotAvailable
}
