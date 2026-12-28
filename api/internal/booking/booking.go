// Package booking reads what someone has bought. Package payment writes it.
package booking

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// ErrNotFound also covers a booking that belongs to someone else.
var ErrNotFound = errors.New("booking not found")

// Booking is the Booking schema in docs/openapi.yaml.
type Booking struct {
	ID         uuid.UUID `json:"id"`
	EventID    uuid.UUID `json:"event_id"`
	Status     string    `json:"status"` // pending_capture, confirmed or capture_failed
	Seats      []Seat    `json:"seats"`
	TotalCents int64     `json:"total_cents"`
	Currency   string    `json:"currency"`
	CreatedAt  time.Time `json:"created_at"`
}

type Seat struct {
	ID      int64  `json:"id"`
	Section string `json:"section"`
	Row     string `json:"row"`
	Number  int32  `json:"number"`
}

type Service struct{ queries *store.Queries }

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{queries: store.New(pool)}
}

// Get returns one of the user's own bookings, or ErrNotFound.
func (s *Service) Get(ctx context.Context, userID, bookingID uuid.UUID) (Booking, error) {
	rows, err := s.queries.GetBooking(ctx, store.GetBookingParams{BookingID: bookingID, UserID: userID})
	if err != nil {
		return Booking{}, fmt.Errorf("read booking: %w", err)
	}
	if len(rows) == 0 { // a booking always has seats
		return Booking{}, ErrNotFound
	}
	b := Booking{
		ID:         rows[0].ID,
		EventID:    rows[0].EventID,
		Status:     rows[0].Status,
		TotalCents: rows[0].TotalCents,
		Currency:   "usd", // a constraint on events allows nothing else
		CreatedAt:  rows[0].CreatedAt.UTC(),
	}
	for _, r := range rows {
		b.Seats = append(b.Seats, Seat{ID: r.SeatID, Section: r.SectionName, Row: r.RowLabel, Number: r.SeatNumber})
	}
	return b, nil
}
