// Package email keeps emails in Postgres until the mail server has taken them,
// so neither a crash nor a mail server that is down loses one.
package email

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	// batch emails are sent at the same time.
	batch = 20
	// sendTimeout is well below the 30 second lease, so two workers don't
	// normally send the same email.
	sendTimeout = 8 * time.Second
)

// The error is only about invalid names, so it is safe to leave out.
var emails, _ = otel.Meter("github.com/jainishbharti05/seatgate/api/internal/email").
	Int64Counter("seatgate.emails", metric.WithDescription("Attempts to send an email, by whether the mail server took it, and emails that were given up"))

func count(ctx context.Context, n int64, result string) {
	emails.Add(ctx, n, metric.WithAttributes(attribute.String("result", result)))
}

// Message is one email to one person.
type Message struct {
	To, Subject, Text, HTML string
	Images                  []Image
}

// Image travels inside the email, because many programs don't load pictures from
// a website, and one from there could tell who reads the email and when.
type Image struct {
	Name string `json:"name"` // unique within the email, without the file type
	PNG  []byte `json:"png"`
}

// Source is the src of the <img> that shows it. Package html/template would
// refuse it as a plain string, because it doesn't know such addresses.
func (i Image) Source() template.URL { return template.URL("cid:" + i.contentID()) }

func (i Image) contentID() string { return i.Name + "@seatgate.example" }

// Queue stores an email for the worker to send. Give it the transaction that
// makes the email necessary, so there is never one without the other. An email
// that could not be sent for as long as validFor is deleted.
func Queue(ctx context.Context, q *store.Queries, m Message, validFor time.Duration) error {
	images := []byte("[]") // not null, which is what no images would become
	if len(m.Images) > 0 {
		var err error
		if images, err = json.Marshal(m.Images); err != nil {
			return fmt.Errorf("queue email: %w", err)
		}
	}
	err := q.QueueEmail(ctx, store.QueueEmailParams{
		Recipient: m.To, Subject: m.Subject, BodyText: m.Text, BodyHtml: m.HTML, Images: images, ValidSeconds: validFor.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("queue email: %w", err)
	}
	return nil
}

// Sender hands an email to a mail server. The id stays the same when an email
// is sent again.
type Sender interface {
	Send(ctx context.Context, id uuid.UUID, m Message) error
}

// Outbox sends what Queue stored.
type Outbox struct {
	queries *store.Queries
	sender  Sender
	logger  *slog.Logger
}

func NewOutbox(pool *pgxpool.Pool, sender Sender, logger *slog.Logger) *Outbox {
	return &Outbox{queries: store.New(pool), sender: sender, logger: logger}
}

// Work sends the emails that are due. One that fails is logged and tried again
// later. If a worker dies between sending an email and deleting it, it is sent
// twice, because the other order could lose it.
func (o *Outbox) Work(ctx context.Context) error {
	due, err := o.queries.LeaseEmails(ctx, batch)
	if err != nil {
		return fmt.Errorf("lease emails: %w", err)
	}
	var sending sync.WaitGroup
	for _, e := range due {
		sending.Go(func() {
			if err := o.send(ctx, e); err != nil && ctx.Err() == nil {
				o.recordFailure(ctx, e, err)
			}
		})
	}
	sending.Wait()
	return nil
}

func (o *Outbox) send(ctx context.Context, e store.LeaseEmailsRow) error {
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	m := Message{To: e.Recipient, Subject: e.Subject, Text: e.BodyText, HTML: e.BodyHtml}
	if err := json.Unmarshal(e.Images, &m.Images); err != nil {
		return fmt.Errorf("read images: %w", err)
	}
	if err := o.sender.Send(sendCtx, e.ID, m); err != nil {
		return err
	}
	count(ctx, 1, "sent")
	// Also during a shutdown, or the next worker sends it again.
	return o.queries.DeleteSentEmail(context.WithoutCancel(ctx), e.ID)
}

func (o *Outbox) recordFailure(ctx context.Context, e store.LeaseEmailsRow, sendErr error) {
	count(ctx, 1, "failed")
	// Mail servers repeat the address in their answers, and addresses don't
	// belong in logs. The reason is in the row.
	o.logger.WarnContext(ctx, "email not sent, trying again later", "email_id", e.ID, "attempts", e.Attempts)
	reason := sendErr.Error()
	if err := o.queries.RecordEmailFailure(ctx, store.RecordEmailFailureParams{ID: e.ID, LastError: &reason}); err != nil {
		o.logger.ErrorContext(ctx, "record email failure", "email_id", e.ID, "error", err)
	}
}

// DeleteExpired gives up emails that nobody needs any more and returns how many.
func (o *Outbox) DeleteExpired(ctx context.Context) (int64, error) {
	n, err := o.queries.DeleteExpiredEmails(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired emails: %w", err)
	}
	if n > 0 {
		count(ctx, n, "expired")
	}
	return n, nil
}
