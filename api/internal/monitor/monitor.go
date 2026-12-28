// Package monitor measures what all processes share: the queues, the seats that
// are left, and how far the worker is behind. The api runs it and not the
// worker, because these numbers must not disappear when the worker does.
// deploy/prometheus/alerts.yml has the alerts on them.
package monitor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// timeout covers all reads for one answer to Prometheus, which waits 4 seconds.
const timeout = 3 * time.Second

// Queue is the part of waitroom.Room that this package needs.
type Queue interface {
	Counts(ctx context.Context, eventID uuid.UUID) (waitroom.Counts, error)
	Ping(ctx context.Context) error
}

type monitor struct {
	queries *store.Queries
	queue   Queue
	logger  *slog.Logger

	dependencyUp      metric.Int64ObservableGauge
	queueLength       metric.Int64ObservableGauge
	admitted          metric.Int64ObservableCounter
	admissionRate     metric.Int64ObservableGauge
	seatsAvailable    metric.Int64ObservableGauge
	holdExpiryLag     metric.Float64ObservableGauge
	unfinishedPayment metric.Float64ObservableGauge
}

// Start publishes the metrics until stop is called. It reads the databases only
// when someone asks for the metrics.
func Start(pool *pgxpool.Pool, queue Queue, logger *slog.Logger) (stop func(), err error) {
	meter := otel.Meter("github.com/jainishbharti05/seatgate/api/internal/monitor")
	m := &monitor{queries: store.New(pool), queue: queue, logger: logger}
	// An assignment to several variables at once can't collect errors, so each
	// one gets its own. They only happen for invalid names.
	var errs [7]error
	m.dependencyUp, errs[0] = meter.Int64ObservableGauge("seatgate.dependency.up",
		metric.WithDescription("1 if the database answers, 0 if not"))
	m.queueLength, errs[1] = meter.Int64ObservableGauge("seatgate.queue.length",
		metric.WithDescription("People waiting, with those who closed the page until they reach the front"))
	m.admitted, errs[2] = meter.Int64ObservableCounter("seatgate.queue.admitted",
		metric.WithDescription("People let in so far. Every api instance reports the same number."))
	m.admissionRate, errs[3] = meter.Int64ObservableGauge("seatgate.queue.admission_rate",
		metric.WithDescription("People to let in per minute, 0 before the sale starts"))
	m.seatsAvailable, errs[4] = meter.Int64ObservableGauge("seatgate.seats.available",
		metric.WithDescription("Seats that are neither held nor sold"))
	m.holdExpiryLag, errs[5] = meter.Float64ObservableGauge("seatgate.hold.expiry_lag", metric.WithUnit("s"),
		metric.WithDescription("How long the oldest expired hold has been waiting for the sweeper"))
	m.unfinishedPayment, errs[6] = meter.Float64ObservableGauge("seatgate.payment.oldest_unfinished", metric.WithUnit("s"),
		metric.WithDescription("How long the oldest payment has been waiting for the worker"))
	if err := errors.Join(errs[:]...); err != nil {
		return nil, fmt.Errorf("create metrics: %w", err)
	}
	registration, err := meter.RegisterCallback(m.observe,
		m.dependencyUp, m.queueLength, m.admitted, m.admissionRate, m.seatsAvailable, m.holdExpiryLag, m.unfinishedPayment)
	if err != nil {
		return nil, fmt.Errorf("register metrics: %w", err)
	}
	return func() { _ = registration.Unregister() }, nil
}

// observe reports only what it could read. A missing number is better than a
// wrong 0, and dependencyUp says why it is missing.
func (m *monitor) observe(ctx context.Context, o metric.Observer) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sales, err := m.observePostgres(ctx, o)
	m.reportDependency(o, "postgres", err)
	m.reportDependency(o, "redis", m.observeQueues(ctx, o, sales))
	return nil
}

func (m *monitor) observePostgres(ctx context.Context, o metric.Observer) ([]store.OpenSalesRow, error) {
	backlog, err := m.queries.Backlog(ctx)
	if err != nil {
		return nil, fmt.Errorf("read backlog: %w", err)
	}
	o.ObserveFloat64(m.holdExpiryLag, backlog.HoldExpiryLag)
	o.ObserveFloat64(m.unfinishedPayment, backlog.OldestUnfinishedPayment)

	sales, err := m.queries.OpenSales(ctx)
	if err != nil {
		return nil, fmt.Errorf("read open sales: %w", err)
	}
	for _, sale := range sales {
		event := metric.WithAttributes(attribute.String("event_id", sale.ID.String()))
		o.ObserveInt64(m.admissionRate, int64(sale.AdmissionRate), event)
		o.ObserveInt64(m.seatsAvailable, sale.SeatsAvailable, event)
	}
	return sales, nil
}

func (m *monitor) observeQueues(ctx context.Context, o metric.Observer, sales []store.OpenSalesRow) error {
	if err := m.queue.Ping(ctx); err != nil { // there may be no sale to ask about
		return err
	}
	for _, sale := range sales {
		counts, err := m.queue.Counts(ctx, sale.ID)
		if err != nil {
			return fmt.Errorf("count queue: %w", err)
		}
		event := metric.WithAttributes(attribute.String("event_id", sale.ID.String()))
		o.ObserveInt64(m.queueLength, int64(counts.Waiting), event)
		o.ObserveInt64(m.admitted, int64(counts.AdmittedTotal), event)
	}
	return nil
}

func (m *monitor) reportDependency(o metric.Observer, name string, err error) {
	var up int64 = 1
	if err != nil {
		up = 0
		m.logger.Warn("monitor can't read", "dependency", name, "error", err)
	}
	o.ObserveInt64(m.dependencyUp, up, metric.WithAttributes(attribute.String("dependency", name)))
}
