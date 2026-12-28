package payment

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// auditWindow is how far back the audit looks at Stripe. It runs every hour,
// so each PaymentIntent is checked many times.
const auditWindow = 24 * time.Hour

// Audit looks for what should be impossible: seats sold twice, claims that
// disagree with their hold, and money taken without a booking. It logs each
// problem as an error, refunds the money, and returns how many it found. With an
// error it could not check everything, and problems is what it found until then.
func (s *Service) Audit(ctx context.Context) (problems int, err error) {
	inDatabase, err := s.auditDatabase(ctx)
	if err != nil {
		return 0, fmt.Errorf("audit database: %w", err)
	}
	atStripe, err := s.auditStripe(ctx)
	if err != nil {
		err = fmt.Errorf("audit stripe: %w", err)
	}
	problems = inDatabase + atStripe
	// The alert depends on this number. Problems count even if the rest could not
	// be checked, but only a complete audit may say that there are none.
	if err == nil || problems > 0 {
		auditViolations.Record(ctx, int64(problems))
	}
	return problems, err
}

func (s *Service) auditDatabase(ctx context.Context) (problems int, err error) {
	soldTwice, err := s.queries.AuditSeatsSoldTwice(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range soldTwice {
		s.logger.ErrorContext(ctx, "audit: seat sold twice", "seat_id", row.SeatID, "times", row.TimesSold)
	}
	drift, err := s.queries.AuditClaimDrift(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range drift {
		s.logger.ErrorContext(ctx, "audit: claim disagrees with its hold", "hold_id", row.HoldID, "seat_id", row.SeatID, "live", row.Live, "hold_status", row.Status)
	}
	mismatch, err := s.queries.AuditBookingMismatch(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range mismatch {
		s.logger.ErrorContext(ctx, "audit: booking has other seats than its hold", "booking_id", row.ID, "hold_id", row.HoldID)
	}
	unbooked, err := s.queries.AuditCapturedWithoutBooking(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range unbooked {
		s.logger.ErrorContext(ctx, "audit: payment captured without a booking", "payment_id", row.ID, "provider_ref", row.ProviderRef)
	}
	tickets, err := s.queries.AuditTicketMismatch(ctx)
	if err != nil {
		return 0, err
	}
	for _, row := range tickets {
		s.logger.ErrorContext(ctx, "audit: a paid seat has no ticket, or a ticket has no paid seat", "booking_id", row.BookingID, "seat_id", row.SeatID)
	}
	return len(soldTwice) + len(drift) + len(mismatch) + len(unbooked) + len(tickets), nil
}

func (s *Service) auditStripe(ctx context.Context) (problems int, err error) {
	paid, err := s.stripe.paidSince(ctx, time.Now().Add(-auditWindow))
	if err != nil {
		return 0, err
	}
	var unknown []string
	var failed []error // one payment that can't be checked doesn't stop the others
	// The database is read after Stripe, so it can only be further along.
	for _, pi := range paid {
		var paymentID *uuid.UUID
		if id, err := uuid.Parse(pi.PaymentID); err == nil {
			paymentID = &id
		}
		p, err := s.queries.PaymentOfIntent(ctx, store.PaymentOfIntentParams{ProviderRef: &pi.ID, PaymentID: paymentID})
		if errors.Is(err, pgx.ErrNoRows) {
			unknown = append(unknown, pi.ID)
			continue
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", pi.ID, err))
			continue
		}
		found, err := s.refundUnbooked(ctx, pi, p)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", pi.ID, err))
			continue
		}
		if found {
			problems++
		}
	}
	if len(unknown) > 0 {
		// Another database can use the same sandbox, or this one is new. A
		// refund here could take away a booking that is fine.
		s.logger.WarnContext(ctx, "audit: paid PaymentIntents that this database doesn't know, left alone", "provider_refs", unknown)
	}
	return problems, errors.Join(failed...)
}

// refundUnbooked refunds a paid PaymentIntent if it belongs to no booking.
func (s *Service) refundUnbooked(ctx context.Context, pi paidIntent, p store.PaymentOfIntentRow) (found bool, err error) {
	if p.ProviderRef != nil && *p.ProviderRef == pi.ID {
		n, err := s.queries.RefundUnbooked(ctx, p.ID) // the worker does the rest
		if err != nil || n == 0 {
			return false, err
		}
	} else {
		if p.Status == statusCreating || p.Status == statusCancelPending {
			return false, nil // its id may be stored in a moment
		}
		if err := s.stripe.refund(ctx, pi.ID, "refund-"+pi.ID); err != nil {
			return false, err
		}
	}
	s.logger.ErrorContext(ctx, "audit: money was taken without a booking, refunding", "payment_id", p.ID, "provider_ref", pi.ID, "status", p.Status)
	return true, nil
}
