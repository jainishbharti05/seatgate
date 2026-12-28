package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"

	"github.com/jainishbharti05/seatgate/api/internal/config"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// load waits until all payments are finished, and then reads the state of the
// event from Postgres and fakepay.
func (r *run) load(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, eventID uuid.UUID) error {
	if err := r.waitUntilFinished(ctx, pool, eventID); err != nil {
		return fmt.Errorf("wait for payments: %w", err)
	}
	// float8 seconds, because Go's time.Duration has no matching type.
	var release float64
	err := pool.QueryRow(ctx, `
		SELECT admit_per_minute, sale_starts_at > lobby_opens_at,
		       (SELECT count(*) FROM seats WHERE event_id = $1),
		       (SELECT coalesce(max(extract(epoch FROM closed_at - expires_at)), 0)::float8
		        FROM holds WHERE event_id = $1 AND status = 'expired')
		FROM events WHERE id = $1`, eventID).Scan(&r.admitPerMinute, &r.hasLobby, &r.seats, &release)
	if err != nil {
		return fmt.Errorf("read event: %w", err)
	}
	r.slowestRelease = time.Duration(release * float64(time.Second))

	rows, err := pool.Query(ctx, `
		SELECT b.hold_id,
		       ARRAY(SELECT bs.seat_id FROM booking_seats bs WHERE bs.booking_id = b.id) AS seat_ids,
		       b.total_cents, coalesce(p.provider_ref, '') AS provider_ref, b.status = 'canceled' AS canceled
		FROM bookings b LEFT JOIN payments p ON p.hold_id = b.hold_id
		WHERE b.event_id = $1 AND b.status IN ('confirmed', 'canceled')`, eventID)
	if err != nil {
		return fmt.Errorf("read bookings: %w", err)
	}
	r.bookings, err = pgx.CollectRows(rows, pgx.RowToStructByPos[booking])
	if err != nil {
		return fmt.Errorf("read bookings: %w", err)
	}
	if r.audits, err = runAudits(ctx, store.New(pool)); err != nil {
		return fmt.Errorf("run audit queries: %w", err)
	}
	if err := r.loadCaptures(ctx, pool, cfg, eventID); err != nil {
		return fmt.Errorf("read captures: %w", err)
	}
	return nil
}

func (r *run) waitUntilFinished(ctx context.Context, pool *pgxpool.Pool, eventID uuid.UUID) error {
	deadline := time.Now().Add(finishTimeout)
	for {
		err := pool.QueryRow(ctx, `
			SELECT count(*) FROM holds h LEFT JOIN payments p ON p.hold_id = h.id
			WHERE h.event_id = $1 AND (h.status IN ('active', 'paying')
			   OR p.status IN ('creating', 'requires_payment', 'capture_pending', 'cancel_pending', 'refund_pending'))`,
			eventID).Scan(&r.unfinished)
		if err != nil || r.unfinished == 0 || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func runAudits(ctx context.Context, q *store.Queries) ([]audit, error) {
	soldTwice, err1 := q.AuditSeatsSoldTwice(ctx)
	drift, err2 := q.AuditClaimDrift(ctx)
	mismatch, err3 := q.AuditBookingMismatch(ctx)
	unbooked, err4 := q.AuditCapturedWithoutBooking(ctx)
	tickets, err5 := q.AuditTicketMismatch(ctx)
	return []audit{
		{"Seats sold twice", len(soldTwice)},
		{"Seats that disagree with their hold", len(drift)},
		{"Bookings with other seats than their hold", len(mismatch)},
		{"Payments taken without a booking", len(unbooked)},
		{"Paid seats without a ticket, or the other way round", len(tickets)},
	}, errors.Join(err1, err2, err3, err4, err5)
}

// loadCaptures asks fakepay which payments took money or gave it back. It leaves out those of
// other events, which are from earlier load tests.
func (r *run) loadCaptures(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, eventID uuid.UUID) error {
	client := stripe.NewClient(cfg.StripeSecretKey, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		URL: &cfg.StripeAPIBase, EnableTelemetry: stripe.Bool(false),
		LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelError},
	})))
	params := &stripe.PaymentIntentListParams{}
	params.Limit = stripe.Int64(100)
	params.AddExpand("data.latest_charge")
	r.captured, r.refunded = map[string]int64{}, map[string]int64{}
	for pi, err := range client.V1PaymentIntents.List(ctx, params).All(ctx) {
		if err != nil {
			return err
		}
		if pi.AmountReceived > 0 {
			r.captured[pi.ID] = pi.AmountReceived
		}
		if pi.LatestCharge != nil && pi.LatestCharge.AmountRefunded > 0 {
			r.refunded[pi.ID] = pi.LatestCharge.AmountRefunded
		}
	}
	rows, err := pool.Query(ctx, `
		SELECT p.provider_ref FROM payments p JOIN holds h ON h.id = p.hold_id
		WHERE h.event_id <> $1 AND p.provider_ref IS NOT NULL`, eventID)
	if err != nil {
		return err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, ref := range others {
		delete(r.captured, ref)
	}
	return err
}

// summary is the part of k6's own results that the report uses.
type summary struct {
	State struct {
		Milliseconds float64 `json:"testRunDurationMs"`
	} `json:"state"`
	Metrics map[string]struct {
		Values map[string]float64 `json:"values"`
	} `json:"metrics"`
}

func readSummary(path string) (s summary, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return summary{}, err
	}
	return s, json.Unmarshal(data, &s)
}

// value is 0 for a metric that k6 never recorded.
func (s summary) value(metric, field string) float64 { return s.Metrics[metric].Values[field] }
