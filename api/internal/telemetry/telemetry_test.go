package telemetry_test

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/jainishbharti05/seatgate/api/internal/telemetry"
)

func TestLogLinesInsideATraceNameIt(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(telemetry.LogTraceIDs(slog.NewJSONHandler(&logs, nil))).With("service", "test")

	logger.InfoContext(t.Context(), "outside")
	require.NotContains(t, logs.String(), "trace_id")

	ctx, span := sdktrace.NewTracerProvider().Tracer("test").Start(t.Context(), "work")
	logger.InfoContext(ctx, "inside")
	require.Contains(t, logs.String(), `"trace_id":"`+span.SpanContext().TraceID().String()+`"`)
}

// The background loops run many queries a second. A trace for each would bury
// the interesting ones.
func TestAQueryOnItsOwnStartsNoTrace(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSampler(telemetry.Sampler(1)), sdktrace.WithSpanProcessor(spans)).Tracer("test")

	_, alone := tracer.Start(t.Context(), "a query of the sweeper", trace.WithSpanKind(trace.SpanKindClient))
	alone.End()
	require.Empty(t, spans.Ended())

	ctx, request := tracer.Start(t.Context(), "a request", trace.WithSpanKind(trace.SpanKindServer))
	_, query := tracer.Start(ctx, "its query", trace.WithSpanKind(trace.SpanKindClient))
	query.End()
	request.End()
	require.Len(t, spans.Ended(), 2)
}

func TestARatioOfZeroRecordsNothing(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSampler(telemetry.Sampler(0)), sdktrace.WithSpanProcessor(spans)).Tracer("test")
	_, span := tracer.Start(t.Context(), "a request")
	span.End()
	require.Empty(t, spans.Ended())
}

func TestWithoutSettingsNothingStarts(t *testing.T) {
	stop, err := telemetry.Start(t.Context(), telemetry.Config{Service: "test"}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	stop()
}

func TestMetricsAreServedUntilStop(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()

	_, err = telemetry.Start(t.Context(), telemetry.Config{Service: "test", MetricsAddr: addr}, slog.New(slog.DiscardHandler))
	require.Error(t, err, "the port is taken")

	require.NoError(t, ln.Close())
	stop, err := telemetry.Start(t.Context(), telemetry.Config{Service: "test", MetricsAddr: addr}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	res, err := http.Get("http://" + addr + "/metrics")
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), "go_goroutines")

	stop()
	_, err = http.Get("http://" + addr + "/metrics")
	require.Error(t, err)
}
