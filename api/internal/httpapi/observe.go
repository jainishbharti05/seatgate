package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

const scope = "github.com/jainishbharti05/seatgate/api/internal/httpapi"

var (
	tracer = otel.Tracer(scope)

	// The errors are only about invalid names, so they are safe to leave out.
	requestDuration, _ = otel.Meter(scope).Float64Histogram("http.server.request.duration", metric.WithUnit("s"),
		metric.WithDescription("Time to answer a request"),
		metric.WithExplicitBucketBoundaries(0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.15, 0.25, 0.5, 1, 2.5, 5))
	bookingRequests, _ = otel.Meter(scope).Int64Counter("seatgate.booking.requests",
		metric.WithDescription("Requests to hold seats, release them or start paying, by result"))
)

// bookingOperations are the requests that seatgate.booking.requests counts.
var bookingOperations = map[string]string{
	"POST /api/events/{event_id}/holds":  "hold",
	"DELETE /api/holds/{hold_id}":        "release",
	"POST /api/holds/{hold_id}/checkout": "checkout",
}

// errorCodeKey leads to a string in the context where writeError leaves the
// code of its answer for observe.
type errorCodeKey struct{}

// observe logs, measures and traces every request. It could use otelhttp, but
// that sees only the URL and not chi's route, and every URL here has an id.
func (s *server) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := r.Context()
		span := trace.SpanFromContext(ctx) // one that does nothing
		healthCheck := r.URL.Path == "/healthz"
		// A live seat map stays open for minutes, so its time says nothing.
		measured := !healthCheck && !strings.HasSuffix(r.URL.Path, "/seats/stream")
		if measured {
			// A trace id that the client sends is ignored, like its request id.
			ctx, span = tracer.Start(ctx, r.Method, trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(attribute.String("seatgate.request_id", requestID(ctx))))
		}
		var errorCode string
		r = r.WithContext(context.WithValue(ctx, errorCodeKey{}, &errorCode))
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			level := slog.LevelInfo
			if healthCheck {
				level = slog.LevelDebug // called every few seconds
			}
			took := time.Since(start)
			s.Logger.Log(ctx, level, "request",
				"request_id", requestID(ctx),
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", float64(took.Microseconds())/1000)
			if measured {
				record(ctx, span, methodAndRoute(r), ww.Status(), errorCode, took)
			}
		}()
		next.ServeHTTP(ww, r)
	})
}

// methodAndRoute has only values from our own list, because a visitor could
// invent endless others and each would become a time series in Prometheus.
func methodAndRoute(r *http.Request) [2]string {
	method, route := r.Method, chi.RouteContext(r.Context()).RoutePattern()
	if !slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}, method) {
		method = "_OTHER" // OpenTelemetry's name for it
	}
	if route == "" {
		route = "unmatched"
	}
	return [2]string{method, route}
}

func record(ctx context.Context, span trace.Span, request [2]string, status int, errorCode string, took time.Duration) {
	method, route := request[0], request[1]
	attrs := []attribute.KeyValue{
		attribute.String("http.request.method", method),
		attribute.String("http.route", route),
		attribute.Int("http.response.status_code", status),
	}
	span.SetName(method + " " + route)
	span.SetAttributes(attrs...)
	if status >= http.StatusInternalServerError {
		span.SetStatus(codes.Error, errorCode)
	}
	span.End()

	requestDuration.Record(ctx, took.Seconds(), metric.WithAttributes(attrs...))
	if operation, ok := bookingOperations[method+" "+route]; ok {
		bookingRequests.Add(ctx, 1, metric.WithAttributes(
			attribute.String("operation", operation),
			attribute.String("result", resultOf(status)),
			attribute.String("code", errorCode)))
	}
}

func resultOf(status int) string {
	switch {
	case status == 0:
		return "abandoned" // the client left before the answer
	case status < http.StatusBadRequest:
		return "ok"
	case status < http.StatusInternalServerError:
		return "refused" // such as a seat that is taken. Nothing is broken.
	default:
		return "error"
	}
}
