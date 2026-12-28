// Package booking reads and cancels what someone has bought, and writes the
// email about it.
// Package payment makes the bookings.
package booking

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

// Refusals that a caller can expect. Check for them with errors.Is.
var (
	ErrNotFound   = errors.New("booking not found") // or it belongs to someone else
	ErrNotPaid    = errors.New("the booking is not paid, so there is nothing to cancel")
	ErrTooLate    = errors.New("it is too close to the start to cancel")
	ErrTicketUsed = errors.New("someone already got in with this booking")
)

const (
	statusConfirmed = "confirmed"
	statusCanceled  = "canceled"
)

// Booking is the Booking schema in docs/openapi.yaml.
type Booking struct {
	ID         uuid.UUID   `json:"id"`
	Status     string      `json:"status"` // pending_capture, confirmed, capture_failed or canceled
	Event      event.Event `json:"event"`
	Seats      []Seat      `json:"seats"`
	TotalCents int64       `json:"total_cents"`
	Currency   string      `json:"currency"`
	CreatedAt  time.Time   `json:"created_at"`
	// Only a canceled booking has the next two.
	CanceledAt *time.Time `json:"canceled_at,omitempty"`
	Refund     string     `json:"refund,omitempty"` // pending or done, and empty if nothing was paid
}

type Seat struct {
	ID      int64  `json:"id"`
	Section string `json:"section"`
	Row     string `json:"row"`
	Number  int32  `json:"number"`
	// Ticket is nil until the booking is confirmed, and always in a list.
	Ticket *Ticket `json:"ticket,omitempty"`
}

// Ticket is what gets someone in, so only its owner may see it.
type Ticket struct {
	Code string   `json:"code"`
	QR   []string `json:"qr"` // see ticket.QR.Rows
}

type Service struct {
	pool    *pgxpool.Pool
	queries *store.Queries
	codes   ticket.Codes
}

func NewService(pool *pgxpool.Pool, codes ticket.Codes) *Service {
	return &Service{pool: pool, queries: store.New(pool), codes: codes}
}

// List returns all bookings of a user without their tickets, newest first.
func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Booking, error) {
	rows, err := s.queries.UserBookings(ctx, store.UserBookingsParams{UserID: userID})
	if err != nil {
		return nil, fmt.Errorf("list bookings: %w", err)
	}
	return group(rows), nil
}

// Get returns one of the user's own bookings with its tickets, or ErrNotFound.
func (s *Service) Get(ctx context.Context, userID, bookingID uuid.UUID) (Booking, error) {
	return get(ctx, s.queries, s.codes, userID, bookingID)
}

// Cancel gives all seats of a booking back and has the money refunded. The
// worker sends the refund, so this doesn't wait for Stripe. Canceling again
// changes nothing and returns the same answer.
func (s *Service) Cancel(ctx context.Context, userID, bookingID uuid.UUID) (Booking, error) {
	var b Booking
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := cancel(ctx, q, userID, bookingID); err != nil {
			return err
		}
		var err error
		b, err = get(ctx, q, s.codes, userID, bookingID)
		return err
	})
	if err != nil {
		return Booking{}, fmt.Errorf("cancel booking: %w", err)
	}
	return b, nil
}

func cancel(ctx context.Context, q *store.Queries, userID, bookingID uuid.UUID) error {
	// A second click waits here until the first one is done.
	_, err := q.LockHoldOfBooking(ctx, store.LockHoldOfBookingParams{BookingID: bookingID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	b, err := q.BookingToCancel(ctx, store.BookingToCancelParams{BookingID: bookingID, NoticeSeconds: event.CancelNotice.Seconds()})
	if err != nil {
		return err
	}
	switch {
	case b.Status == statusCanceled:
		return nil
	case b.Status != statusConfirmed:
		return ErrNotPaid
	case !b.InTime:
		return ErrTooLate
	}
	unused, err := q.DeleteUnusedTickets(ctx, bookingID)
	if err != nil {
		return err
	}
	if unused != b.Seats {
		return ErrTicketUsed // and the rollback brings the other tickets back
	}
	released, err := q.CancelBooking(ctx, bookingID)
	if err != nil {
		return err
	}
	if released != 1 {
		return fmt.Errorf("booking %s has no booked hold", bookingID)
	}
	return nil
}

func get(ctx context.Context, q *store.Queries, codes ticket.Codes, userID, bookingID uuid.UUID) (Booking, error) {
	rows, err := q.UserBookings(ctx, store.UserBookingsParams{UserID: userID, BookingID: &bookingID})
	if err != nil {
		return Booking{}, fmt.Errorf("read booking: %w", err)
	}
	if len(rows) == 0 { // a booking always has seats
		return Booking{}, ErrNotFound
	}
	b := group(rows)[0]
	for i, row := range rows { // one row per seat, in the same order
		if row.TicketID == nil {
			continue
		}
		code := codes.Code(*row.TicketID)
		qr, err := ticket.NewQR(code)
		if err != nil {
			return Booking{}, err
		}
		b.Seats[i].Ticket = &Ticket{Code: code, QR: qr.Rows()}
	}
	return b, nil
}

// group nests the flat query result. The query sorts by booking, so a new one
// starts exactly where the id changes.
func group(rows []store.UserBookingsRow) []Booking {
	bookings := []Booking{} // not nil, because nil becomes null in JSON
	for _, r := range rows {
		if len(bookings) == 0 || bookings[len(bookings)-1].ID != r.ID {
			bookings = append(bookings, Booking{
				ID:     r.ID,
				Status: r.Status,
				Event: event.FromRow(store.GetEventRow{
					Event: r.Event, Name: r.Name, Category: r.Category, Artwork: r.Artwork, TmdbID: r.TmdbID,
					PosterKey: r.PosterKey, Venue: r.Venue, City: r.City, TimeZone: r.TimeZone,
				}),
				TotalCents: r.TotalCents,
				Currency:   r.Event.Currency,
				CreatedAt:  r.CreatedAt.UTC(),
				CanceledAt: r.CanceledAt,
				Refund:     refund(r),
			})
		}
		b := &bookings[len(bookings)-1]
		b.Seats = append(b.Seats, Seat{ID: r.SeatID, Section: r.SectionName, Row: r.RowLabel, Number: r.SeatNumber})
	}
	return bookings
}

func refund(r store.UserBookingsRow) string {
	switch {
	case r.Status != statusCanceled || r.PaymentStatus == nil:
		return ""
	case *r.PaymentStatus == "refunded":
		return "done"
	default:
		return "pending"
	}
}
