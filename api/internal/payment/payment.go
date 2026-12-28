// Package payment turns a hold into a booking. The card is authorized first,
// then the seats are booked in Postgres, and only then is the money taken.
// docs/DATA_MODEL.md explains each statement, and docs/adr/0004 the order.
//
// payments.status is the work queue. Nothing here keeps a transaction open
// during a call to Stripe, so every step can be cut off and done again.
package payment

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/idempotency"
	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// Refusals that a caller can expect, next to hold.ErrNotFound and
// hold.ErrAlreadyBooked. Check for them with errors.Is.
var (
	ErrHoldEnded      = errors.New("the hold has expired or was released")
	ErrProvider       = errors.New("the payment provider did not do what we asked")
	ErrInvalidWebhook = errors.New("the webhook is not from Stripe")
)

// The values of payments.status that the code compares with.
const (
	statusCreating        = "creating"
	statusRequiresPayment = "requires_payment"
	statusCapturePending  = "capture_pending"
	statusCaptured        = "captured"
	statusCancelPending   = "cancel_pending"
	statusRefundPending   = "refund_pending"
)

const currency = "usd" // a constraint on payments allows nothing else

// checkoutStripeTimeout leaves time to answer within the api's own limit.
const checkoutStripeTimeout = 4 * time.Second

type Service struct {
	pool    *pgxpool.Pool
	queries *store.Queries
	stripe  *Stripe
	logger  *slog.Logger
	// OnConfirmed runs in the transaction that confirms a booking, so either both
	// happen or neither. It can be nil. Only the worker confirms bookings.
	OnConfirmed func(ctx context.Context, q *store.Queries, bookingID uuid.UUID) error
}

func NewService(pool *pgxpool.Pool, stripe *Stripe, logger *slog.Logger) *Service {
	// Prometheus notices the first one only if the counter was 0 before.
	capturesRefused.Add(context.Background(), 0)
	return &Service{pool: pool, queries: store.New(pool), stripe: stripe, logger: logger}
}

// started is the part of a Checkout that is stored for repeated requests.
type started struct {
	PaymentID   uuid.UUID `json:"payment_id"`
	AmountCents int64     `json:"amount_cents"`
	Currency    string    `json:"currency"`
	ExpiresAt   time.Time `json:"expires_at"` // the extended hold expiry
}

// Checkout is what the browser needs to collect the card. It is the Checkout
// schema in docs/openapi.yaml.
type Checkout struct {
	started
	// ClientSecret lets the browser confirm this one payment. It is never
	// stored or logged, but read from Stripe again when needed.
	ClientSecret string `json:"client_secret"`
}

// Checkout starts paying for a hold and extends it once. Repeating it, with
// the same key or another one, returns the same payment for as long as the
// hold is open.
func (s *Service) Checkout(ctx context.Context, key string, userID, holdID uuid.UUID) (c Checkout, replayed bool, err error) {
	hash := sha256.Sum256(holdID[:])
	c.started, replayed, err = idempotency.Do(ctx, s.pool, idempotency.Request{
		UserID: userID, Key: key, Endpoint: "checkout", Hash: hash[:], Status: http.StatusOK,
	}, func(q *store.Queries) (started, error) {
		return start(ctx, q, userID, holdID)
	})
	if err != nil {
		return Checkout{}, false, fmt.Errorf("start checkout: %w", err)
	}
	// If the process dies here, the worker finds the payment and goes on.
	c.ClientSecret, err = s.clientSecret(ctx, c.PaymentID)
	if err != nil {
		return Checkout{}, false, fmt.Errorf("start checkout: %w", err)
	}
	return c, replayed, nil
}

func start(ctx context.Context, q *store.Queries, userID, holdID uuid.UUID) (started, error) {
	rows, err := q.StartPayment(ctx, store.StartPaymentParams{HoldID: holdID, UserID: userID})
	if err != nil {
		return started{}, err
	}
	if len(rows) == 1 {
		id, err := q.InsertPayment(ctx, store.InsertPaymentParams{HoldID: holdID, AmountCents: rows[0].TotalCents})
		return started{id, rows[0].TotalCents, currency, rows[0].ExpiresAt.UTC()}, err
	}

	h, err := q.GetHold(ctx, store.GetHoldParams{HoldID: holdID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return started{}, hold.ErrNotFound
	}
	if err != nil {
		return started{}, err
	}
	switch h.Status {
	case "paying": // started before, for example in another tab
		id, err := q.PaymentIDByHold(ctx, holdID)
		return started{id, h.TotalCents, currency, h.ExpiresAt.UTC()}, err
	case "booked":
		return started{}, hold.ErrAlreadyBooked
	default:
		return started{}, ErrHoldEnded
	}
}

// clientSecret returns the secret of the payment's one PaymentIntent, and
// creates that first if it doesn't exist yet.
func (s *Service) clientSecret(ctx context.Context, paymentID uuid.UUID) (secret string, err error) {
	ctx, span := startSpan(ctx, "start payment", paymentIDAttr(paymentID))
	defer func() { endSpan(span, err) }()
	p, err := s.queries.GetPayment(ctx, paymentID)
	if err != nil {
		return "", err
	}
	stripeCtx, cancel := context.WithTimeout(ctx, checkoutStripeTimeout)
	defer cancel()

	var pi intent
	if p.Status == statusCreating {
		pi, err = s.createIntent(stripeCtx, p)
		if err != nil {
			s.recordFailure(ctx, p, err)
			return "", fmt.Errorf("%w: %w", ErrProvider, err)
		}
		// The hold may have ended meanwhile, or the worker was faster.
		p, err = s.queries.GetPayment(ctx, paymentID)
		if err != nil {
			return "", err
		}
	}
	switch p.Status {
	case statusRequiresPayment:
	case statusCapturePending, statusCaptured:
		return "", hold.ErrAlreadyBooked
	default:
		return "", ErrHoldEnded
	}
	// Only the PaymentIntent in our database may ever be paid.
	if pi.ID != *p.ProviderRef {
		pi, err = s.stripe.get(stripeCtx, *p.ProviderRef)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrProvider, err)
		}
	}
	return pi.clientSecret, nil
}

// createIntent creates the PaymentIntent and saves its id. The api and the
// worker can do this at the same time, because both use the same idempotency
// key. If a new key ever leads to a second PaymentIntent, only the first one
// is saved. Nobody can pay the other one, since its secret is never given out.
func (s *Service) createIntent(ctx context.Context, p store.Payment) (intent, error) {
	pi, err := s.stripe.create(ctx, p)
	if err != nil {
		return intent{}, err
	}
	saved, err := s.queries.SetPaymentCreated(ctx, store.SetPaymentCreatedParams{ProviderRef: &pi.ID, ID: p.ID})
	if err != nil {
		return intent{}, err
	}
	if saved == 0 {
		// Either the other process saved it, or the hold ended.
		_, err = s.queries.CancelLatePayment(ctx, store.CancelLatePaymentParams{ProviderRef: &pi.ID, ID: p.ID})
	}
	return pi, err
}

// recordFailure makes the payment due again soon.
func (s *Service) recordFailure(ctx context.Context, p store.Payment, cause error) {
	stepFailures.Add(ctx, 1, metric.WithAttributes(attribute.String("status", p.Status)))
	s.logger.WarnContext(ctx, "payment step failed", "payment_id", p.ID, "status", p.Status, "attempts", p.Attempts, "error", cause)
	message := cause.Error()
	// Even if the shopper has closed the page and ctx is canceled.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	err := s.queries.RecordPaymentFailure(ctx, store.RecordPaymentFailureParams{
		ID: p.ID, Status: p.Status, LastError: &message, KeyVersion: nextKeyVersion(p, cause),
	})
	if err != nil {
		// The lease runs out by itself, so this only costs time.
		s.logger.ErrorContext(ctx, "record payment failure", "payment_id", p.ID, "error", err)
	}
}
