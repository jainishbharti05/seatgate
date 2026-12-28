package payment

import (
	"context"
	"uuid"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const scope = "github.com/jainishbharti05/seatgate/api/internal/payment"

var (
	tracer = otel.Tracer(scope)
	meter  = otel.Meter(scope)

	// The errors are only about invalid names, so they are safe to leave out.
	bookings, _ = meter.Int64Counter("seatgate.bookings",
		metric.WithDescription("Holds that became bookings, by whether a webhook or asking Stripe brought the news"))
	webhooks, _ = meter.Int64Counter("seatgate.webhooks",
		metric.WithDescription("Webhooks received, new ones and duplicates"))
	stepFailures, _ = meter.Int64Counter("seatgate.payment.step_failures",
		metric.WithDescription("Steps of a payment that failed and will be tried again, by the payment's status"))
	capturesRefused, _ = meter.Int64Counter("seatgate.captures.refused",
		metric.WithDescription("Bookings undone because the money could not be taken"))
	auditViolations, _ = meter.Int64Gauge("seatgate.audit.violations",
		metric.WithDescription("Problems that the last audit found"))
)

func paymentIDAttr(id uuid.UUID) attribute.KeyValue {
	return attribute.String("seatgate.payment_id", id.String())
}

func holdIDAttr(id uuid.UUID) attribute.KeyValue {
	return attribute.String("seatgate.hold_id", id.String())
}

// startSpan starts a trace of its own, or a part of the current one if there is
// one.
func startSpan(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return tracer.Start(ctx, name, trace.WithAttributes(attrs...))
}

func endSpan(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}
