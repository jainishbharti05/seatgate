package payment

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const webhookBatch = 50

// Inbox stores webhooks. It is separate from Service because the api only
// receives them and answers fast. The worker does the rest.
type Inbox struct {
	queries *store.Queries
	secret  string
}

func NewInbox(pool *pgxpool.Pool, secret string) *Inbox {
	return &Inbox{queries: store.New(pool), secret: secret}
}

// Receive checks that Stripe signed the raw body, and stores the event by its
// id, so an event that arrives twice is stored once.
func (i *Inbox) Receive(ctx context.Context, body []byte, signature string) error {
	event, err := webhook.ConstructEvent(body, signature, i.secret)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidWebhook, err)
	}
	switch event.Type {
	case stripe.EventTypePaymentIntentAmountCapturableUpdated, stripe.EventTypePaymentIntentSucceeded:
	default:
		return nil // nothing depends on the others
	}
	var pi stripe.PaymentIntent
	if err := json.Unmarshal(event.Data.Raw, &pi); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidWebhook, err)
	}
	// The full event has the client secret in it, so keep only what we use.
	payload, err := json.Marshal(newIntent(&pi))
	if err != nil {
		return err
	}
	added, err := i.queries.InsertWebhookEvent(ctx, store.InsertWebhookEventParams{
		EventID: event.ID, Type: string(event.Type), Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("store webhook: %w", err)
	}
	result := "new"
	if added == 0 {
		result = "duplicate"
	}
	webhooks.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	return nil
}

// ProcessWebhooks acts on stored events. One that fails is tried again when
// its lease runs out.
func (s *Service) ProcessWebhooks(ctx context.Context) error {
	events, err := s.queries.LeaseWebhookEvents(ctx, webhookBatch)
	if err != nil {
		return fmt.Errorf("lease webhooks: %w", err)
	}
	for _, event := range events {
		if err := s.processWebhook(ctx, event); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.logger.ErrorContext(ctx, "webhook failed", "event_id", event.EventID, "attempts", event.Attempts, "error", err)
			message := err.Error()
			if err := s.queries.RecordWebhookFailure(ctx, store.RecordWebhookFailureParams{EventID: event.EventID, LastError: &message}); err != nil {
				return fmt.Errorf("record webhook failure: %w", err)
			}
		}
	}
	return nil
}

func (s *Service) processWebhook(ctx context.Context, event store.LeaseWebhookEventsRow) (err error) {
	ctx, span := startSpan(ctx, "process webhook", attribute.String("seatgate.webhook_id", event.EventID))
	defer func() { endSpan(span, err) }()
	var pi intent
	if err := json.Unmarshal(event.Payload, &pi); err != nil {
		return err
	}
	if err := s.apply(ctx, pi, "webhook"); err != nil {
		return err
	}
	return s.queries.MarkWebhookProcessed(ctx, event.EventID)
}

// DeleteOldWebhooks forgets events a month after they were processed, and
// returns how many it deleted.
func (s *Service) DeleteOldWebhooks(ctx context.Context) (int64, error) {
	n, err := s.queries.DeleteOldWebhookEvents(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete old webhooks: %w", err)
	}
	return n, nil
}
