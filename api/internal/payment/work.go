package payment

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	// workBatch payments are worked on at the same time. Stripe's sandbox
	// allows 25 requests a second.
	workBatch = 20
	// stepTimeout is well below the 30 second lease, so two workers don't
	// normally work on the same payment. If they do, nothing breaks.
	stepTimeout = 8 * time.Second
)

// Work takes the payments that are due and moves each one a step further. A
// step that fails is logged and tried again later.
func (s *Service) Work(ctx context.Context) error {
	due, err := s.queries.LeasePaymentWork(ctx, workBatch)
	if err != nil {
		return fmt.Errorf("lease payments: %w", err)
	}
	var steps sync.WaitGroup
	for _, p := range due {
		steps.Go(func() {
			stepCtx, cancel := context.WithTimeout(ctx, stepTimeout)
			defer cancel()
			if err := s.step(stepCtx, p); err != nil && ctx.Err() == nil {
				s.recordFailure(ctx, p, err)
			}
		})
	}
	steps.Wait()
	return nil
}

func (s *Service) step(ctx context.Context, p store.Payment) (err error) {
	ctx, span := startSpan(ctx, "payment "+p.Status, paymentIDAttr(p.ID), holdIDAttr(p.HoldID))
	defer func() { endSpan(span, err) }()
	switch p.Status {
	case statusCreating:
		_, err := s.createIntent(ctx, p)
		return err
	case statusRequiresPayment:
		// This covers webhooks that never arrive.
		pi, err := s.stripe.get(ctx, *p.ProviderRef)
		if err != nil {
			return err
		}
		return s.apply(ctx, pi, "polling")
	case statusCapturePending:
		return s.finishCapture(ctx, p)
	case statusCancelPending:
		return s.finishCancel(ctx, p)
	case statusRefundPending:
		if err := s.stripe.refund(ctx, *p.ProviderRef, idempotencyKey("refund", p)); err != nil {
			return err
		}
		_, err := s.queries.MarkRefunded(ctx, p.ID)
		return err
	default:
		return fmt.Errorf("no step for status %q", p.Status)
	}
}

// ask returns the state after a call. If the call failed, the error alone
// doesn't say whether it worked, so this reads the current state from Stripe.
// callErr is then still set, for the case that the state has not changed.
func (s *Service) ask(ctx context.Context, p store.Payment, call func(context.Context, store.Payment) (intent, error)) (pi intent, callErr, err error) {
	pi, callErr = call(ctx, p)
	if callErr == nil {
		return pi, nil, nil
	}
	pi, err = s.stripe.get(ctx, *p.ProviderRef)
	if err != nil {
		return intent{}, callErr, errors.Join(callErr, err)
	}
	return pi, callErr, nil
}

func (s *Service) finishCapture(ctx context.Context, p store.Payment) error {
	pi, callErr, err := s.ask(ctx, p, s.stripe.capture)
	if err != nil {
		return err
	}
	switch pi.Status {
	case intentPaid:
		return s.confirm(ctx, p)
	case intentCanceled:
		return s.failCapture(ctx, p, pi)
	case intentNeedsCard, intentNeedsConfirmation, intentNeedsAction:
		// The shopper could still pay it, but not for these seats.
		if _, err := s.stripe.cancel(ctx, p); err != nil {
			return err
		}
		return s.failCapture(ctx, p, pi)
	default:
		return errors.Join(callErr, fmt.Errorf("not captured, the PaymentIntent is %s", pi.Status))
	}
}

// confirm records that the money was taken and gives out the tickets.
func (s *Service) confirm(ctx context.Context, p store.Payment) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		confirmed, err := q.MarkCaptured(ctx, p.ID)
		if err != nil || len(confirmed) == 0 || s.OnConfirmed == nil {
			return err
		}
		return s.OnConfirmed(ctx, q, confirmed[0])
	})
	if err != nil {
		return fmt.Errorf("confirm booking: %w", err)
	}
	return nil
}

// failCapture gives the seats back, because the money can't be taken any more.
func (s *Service) failCapture(ctx context.Context, p store.Payment, pi intent) error {
	reason := "the PaymentIntent was " + pi.Status + " at capture"
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if _, err := q.LockHold(ctx, p.HoldID); err != nil {
			return err
		}
		_, err := q.FailCapture(ctx, store.FailCaptureParams{ID: p.ID, LastError: &reason})
		return err
	})
	if err != nil {
		return fmt.Errorf("give up capture: %w", err)
	}
	capturesRefused.Add(ctx, 1)
	s.logger.ErrorContext(ctx, "capture refused for good, seats released", "payment_id", p.ID, "hold_id", p.HoldID, "intent_status", pi.Status)
	return nil
}

func (s *Service) finishCancel(ctx context.Context, p store.Payment) error {
	if p.ProviderRef == nil {
		// Nobody was given a secret, so nobody can pay. If a PaymentIntent
		// still turns up, CancelLatePayment brings the payment back here.
		_, err := s.queries.MarkCanceled(ctx, p.ID)
		return err
	}
	pi, callErr, err := s.ask(ctx, p, s.stripe.cancel)
	if err != nil {
		return err
	}
	switch pi.Status {
	case intentCanceled:
		_, err := s.queries.MarkCanceled(ctx, p.ID)
		return err
	case intentPaid:
		s.logger.ErrorContext(ctx, "money was taken without a booking, refunding", "payment_id", p.ID, "hold_id", p.HoldID)
		_, err := s.queries.MarkRefundPending(ctx, p.ID)
		return err
	default:
		return errors.Join(callErr, fmt.Errorf("not canceled, the PaymentIntent is %s", pi.Status))
	}
}
