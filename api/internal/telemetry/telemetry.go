// Package telemetry sends traces to an OpenTelemetry collector such as Jaeger,
// serves metrics for Prometheus, and puts trace ids into the logs.
//
// Other packages use only OpenTelemetry's own API: otel.Tracer and otel.Meter.
// Those do nothing until Start connects them, so tests need no setup.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otelprometheus "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const stopTimeout = 5 * time.Second

type Config struct {
	Service string // the name in Jaeger, such as seatgate-api
	// TracesEndpoint is the URL of the collector. Without one there are no traces.
	TracesEndpoint string
	TraceRatio     float64 // the share of traces to keep, from 0 to 1
	// MetricsAddr is where Prometheus can read the metrics. Without one there are
	// none. It must not be public, because the numbers are not for visitors.
	MetricsAddr string
}

// Start turns on what cfg asks for. Call stop at the end, which sends the last
// traces.
func Start(ctx context.Context, cfg Config, logger *slog.Logger) (stop func(), err error) {
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { logger.Warn("telemetry", "error", err) }))
	var stops []func(context.Context) error
	stop = func() {
		// ctx is cancelled by now, so this needs a fresh one.
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
		defer cancel()
		for _, f := range stops {
			if err := f(stopCtx); err != nil {
				logger.Warn("stop telemetry", "error", err)
			}
		}
	}

	if cfg.MetricsAddr != "" {
		stopMetrics, err := serveMetrics(cfg.MetricsAddr, logger)
		if err != nil {
			return nil, fmt.Errorf("serve metrics: %w", err)
		}
		stops = append(stops, stopMetrics)
	}
	if cfg.TracesEndpoint != "" {
		stopTraces, err := sendTraces(ctx, cfg)
		if err != nil {
			stop()
			return nil, fmt.Errorf("send traces: %w", err)
		}
		stops = append(stops, stopTraces)
	}
	return stop, nil
}

func sendTraces(ctx context.Context, cfg Config) (stop func(context.Context) error, err error) {
	// It connects when it has something to send, so the collector can be down.
	exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(strings.TrimSuffix(cfg.TracesEndpoint, "/")+"/v1/traces"))
	if err != nil {
		return nil, err
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithSampler(Sampler(cfg.TraceRatio)),
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", cfg.Service))),
	)
	otel.SetTracerProvider(provider)
	return provider.Shutdown, nil
}

func serveMetrics(addr string, logger *slog.Logger) (stop func(context.Context) error, err error) {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	exporter, err := otelprometheus.New(otelprometheus.WithRegisterer(registry),
		otelprometheus.WithoutScopeInfo(), otelprometheus.WithoutTargetInfo())
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(exporter))
	otel.SetMeterProvider(provider)

	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			logger.Error("metrics server stopped", "error", err)
		}
	}()
	return func(ctx context.Context) error {
		return errors.Join(srv.Shutdown(ctx), provider.Shutdown(ctx))
	}, nil
}

// Sampler keeps a share of all traces, always whole ones. A trace has to start
// with a request or a piece of work. A query on its own, as the background loops
// make them many times a second, starts none.
func Sampler(ratio float64) sdktrace.Sampler {
	return sdktrace.ParentBased(noLoneQueries{sdktrace.TraceIDRatioBased(ratio)})
}

type noLoneQueries struct{ sdktrace.Sampler } // embedded, so Description comes from it

func (s noLoneQueries) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	if p.Kind == trace.SpanKindClient {
		return sdktrace.NeverSample().ShouldSample(p)
	}
	return s.Sampler.ShouldSample(p)
}

// LogTraceIDs adds the id of the current trace to each log line that is written
// with a context.
func LogTraceIDs(h slog.Handler) slog.Handler { return logHandler{h} }

type logHandler struct{ slog.Handler }

func (h logHandler) Handle(ctx context.Context, r slog.Record) error {
	if span := trace.SpanContextFromContext(ctx); span.IsSampled() {
		r.AddAttrs(slog.String("trace_id", span.TraceID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

// WithAttrs and WithGroup keep the wrapper around the new handler.
func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler { return logHandler{h.Handler.WithGroup(name)} }
