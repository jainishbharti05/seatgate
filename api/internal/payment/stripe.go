package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/stripe/stripe-go/v87"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/propagation"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// The states of a PaymentIntent that matter here.
const (
	intentAuthorized = string(stripe.PaymentIntentStatusRequiresCapture)
	intentPaid       = string(stripe.PaymentIntentStatusSucceeded)
	intentCanceled   = string(stripe.PaymentIntentStatusCanceled)

	intentNeedsCard         = string(stripe.PaymentIntentStatusRequiresPaymentMethod)
	intentNeedsConfirmation = string(stripe.PaymentIntentStatusRequiresConfirmation)
	intentNeedsAction       = string(stripe.PaymentIntentStatusRequiresAction)
)

// intent is what we need to know about a PaymentIntent. It is also what the
// webhook inbox stores, so it has no JSON name for the client secret.
type intent struct {
	ID               string `json:"id"`
	Status           string `json:"status"`
	Currency         string `json:"currency"`
	AmountCapturable int64  `json:"amount_capturable"`
	AmountReceived   int64  `json:"amount_received"`
	clientSecret     string // JSON ignores fields that start with a small letter
}

func newIntent(pi *stripe.PaymentIntent) intent {
	return intent{
		ID: pi.ID, Status: string(pi.Status), Currency: string(pi.Currency),
		AmountCapturable: pi.AmountCapturable, AmountReceived: pi.AmountReceived,
		clientSecret: pi.ClientSecret,
	}
}

// paymentIDKey is the metadata that says which payment a PaymentIntent is for.
const paymentIDKey = "payment_id"

// Stripe makes the few calls that this package needs.
type Stripe struct{ client *stripe.Client }

// noTraceHeaders keeps our trace ids to ourselves.
var noTraceHeaders = otelhttp.WithPropagators(propagation.NewCompositeTextMapPropagator())

// NewStripe connects to Stripe, or to the fakepay server at baseURL if it is
// not empty.
func NewStripe(key, baseURL string) *Stripe {
	cfg := &stripe.BackendConfig{
		// Lost answers are retried once with the same idempotency key. After
		// that, the payment worker tries again later.
		MaxNetworkRetries: stripe.Int64(1),
		// The transport adds each call to the trace and measures it.
		HTTPClient:      &http.Client{Timeout: 10 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport, noTraceHeaders)},
		EnableTelemetry: stripe.Bool(false),
		// The library's own log lines could contain client secrets.
		LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull},
	}
	if baseURL != "" {
		cfg.URL = stripe.String(baseURL)
	}
	return &Stripe{stripe.NewClient(key, stripe.WithBackends(stripe.NewBackendsWithConfig(cfg)))}
}

// idempotencyKey is the same for every attempt until Stripe has stored an error
// under it. See RecordPaymentFailure.
func idempotencyKey(operation string, p store.Payment) string {
	return fmt.Sprintf("%s-%s-%d", operation, p.ID, p.KeyVersion)
}

func (s *Stripe) create(ctx context.Context, p store.Payment) (intent, error) {
	params := &stripe.PaymentIntentCreateParams{
		Amount:        stripe.Int64(p.AmountCents),
		Currency:      stripe.String(p.Currency),
		CaptureMethod: stripe.String(string(stripe.PaymentIntentCaptureMethodManual)),
		// Not every payment method can be authorized first and captured later.
		AllowedPaymentMethodTypes: stripe.StringSlice([]string{"card"}),
	}
	params.AddMetadata(paymentIDKey, p.ID.String())
	params.SetIdempotencyKey(idempotencyKey("create", p))
	return result(s.client.V1PaymentIntents.Create(ctx, params))
}

func (s *Stripe) get(ctx context.Context, ref string) (intent, error) {
	return result(s.client.V1PaymentIntents.Retrieve(ctx, ref, nil))
}

// capture takes the full authorized amount.
func (s *Stripe) capture(ctx context.Context, p store.Payment) (intent, error) {
	params := &stripe.PaymentIntentCaptureParams{}
	params.SetIdempotencyKey(idempotencyKey("capture", p))
	return result(s.client.V1PaymentIntents.Capture(ctx, *p.ProviderRef, params))
}

func (s *Stripe) cancel(ctx context.Context, p store.Payment) (intent, error) {
	params := &stripe.PaymentIntentCancelParams{}
	params.SetIdempotencyKey(idempotencyKey("cancel", p))
	return result(s.client.V1PaymentIntents.Cancel(ctx, *p.ProviderRef, params))
}

// paidIntent is a PaymentIntent whose money was taken and not refunded.
type paidIntent struct {
	ID        string
	PaymentID string // from the metadata that create sets
}

// paidSince lists the paid ones among the PaymentIntents created since then.
func (s *Stripe) paidSince(ctx context.Context, since time.Time) ([]paidIntent, error) {
	params := &stripe.PaymentIntentListParams{
		CreatedRange: &stripe.RangeQueryParams{GreaterThanOrEqual: since.Unix()},
	}
	params.Limit = stripe.Int64(100)
	params.AddExpand("data.latest_charge")
	var paid []paidIntent
	// All asks for the next page when it needs one.
	for pi, err := range s.client.V1PaymentIntents.List(ctx, params).All(ctx) {
		if err != nil {
			return nil, cleanError(err)
		}
		if string(pi.Status) != intentPaid || pi.LatestCharge != nil && pi.LatestCharge.Refunded {
			continue
		}
		paid = append(paid, paidIntent{ID: pi.ID, PaymentID: pi.Metadata[paymentIDKey]})
	}
	return paid, nil
}

// refund gives all the money back. A payment that was refunded before counts
// as a success.
func (s *Stripe) refund(ctx context.Context, ref, idempotencyKey string) error {
	params := &stripe.RefundCreateParams{PaymentIntent: &ref}
	params.SetIdempotencyKey(idempotencyKey)
	_, err := s.client.V1Refunds.Create(ctx, params)
	err = cleanError(err)
	var refused *stripeError
	if errors.As(err, &refused) && refused.code == stripe.ErrorCodeChargeAlreadyRefunded {
		return nil
	}
	return err
}

func result(pi *stripe.PaymentIntent, err error) (intent, error) {
	if err != nil {
		return intent{}, cleanError(err)
	}
	return newIntent(pi), nil
}

// stripeError is an answer from Stripe that says no. The library's own error
// prints the whole PaymentIntent with its client secret, which must not get
// into logs or the database.
type stripeError struct {
	status    int
	errorType stripe.ErrorType
	code      stripe.ErrorCode
	message   string
	requestID string
}

func (e *stripeError) Error() string {
	return fmt.Sprintf("stripe answered %d %s %s: %s (request %s)", e.status, e.errorType, e.code, e.message, e.requestID)
}

func cleanError(err error) error {
	if err == nil {
		return nil
	}
	var answer *stripe.Error
	if errors.As(err, &answer) {
		return &stripeError{answer.HTTPStatusCode, answer.Type, answer.Code, answer.Msg, answer.RequestID}
	}
	var noAnswer *url.Error
	if errors.As(err, &noAnswer) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	// The library quotes answers that it can't read.
	return errors.New("stripe sent an answer that could not be read")
}

// nextKeyVersion decides whether the next attempt needs a new idempotency key.
// Stripe stores the errors it answers with, even a 500, and would only repeat
// them. Without an answer the same key must be used again, because the request
// may have worked. A 409 or 429 was refused before it ran.
func nextKeyVersion(p store.Payment, err error) int32 {
	var answer *stripeError
	if errors.As(err, &answer) && answer.status != http.StatusConflict && answer.status != http.StatusTooManyRequests {
		return p.KeyVersion + 1
	}
	return p.KeyVersion
}
