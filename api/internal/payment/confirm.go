package payment

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// apply acts on what Stripe says about a PaymentIntent. It doesn't matter if
// the news comes from a webhook or from asking, how often, or in which order,
// because the locked hold decides what happens.
func (s *Service) apply(ctx context.Context, pi intent) error {
	var authorized int64
	switch pi.Status {
	case intentAuthorized:
		authorized = pi.AmountCapturable
	case intentPaid:
		authorized = pi.AmountReceived
	default:
		return nil // the shopper hasn't paid yet
	}

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		// The sweeper, a user who cancels and a second webhook all need this
		// lock too. One goes first, and the others see the new status.
		h, err := q.LockHoldForPayment(ctx, &pi.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			s.logger.Warn("payment for an unknown PaymentIntent", "provider_ref", pi.ID)
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Status {
		case "paying":
			// Even if the time has just run out: the seats are still ours.
			if authorized != h.TotalCents || pi.Currency != currency {
				s.logger.Error("wrong amount authorized, canceling",
					"hold_id", h.ID, "provider_ref", pi.ID, "want_cents", h.TotalCents, "got_cents", authorized, "currency", pi.Currency)
				_, err := q.ReleaseHold(ctx, store.ReleaseHoldParams{HoldID: h.ID, UserID: h.UserID})
				return err
			}
			return book(ctx, q, h)
		case "booked":
			return nil // heard before
		case "expired", "released":
			// The seats are gone. The statement that ended the hold has
			// already done this, so it is only a safety net.
			_, err := q.MarkCancelPending(ctx, h.ID)
			return err
		default:
			s.logger.Error("payment for a hold that never started checkout", "hold_id", h.ID, "status", h.Status)
			return nil
		}
	})
	if err != nil {
		return fmt.Errorf("confirm payment: %w", err)
	}
	return nil
}

func book(ctx context.Context, q *store.Queries, h store.LockHoldForPaymentRow) error {
	bookingID, err := q.BookHold(ctx, h.ID)
	if err != nil {
		return err
	}
	seats, err := q.InsertBookingSeats(ctx, store.InsertBookingSeatsParams{BookingID: bookingID, HoldID: h.ID})
	if err != nil {
		return err
	}
	if seats == 0 {
		return fmt.Errorf("hold %s has no seats", h.ID)
	}
	return nil
}
