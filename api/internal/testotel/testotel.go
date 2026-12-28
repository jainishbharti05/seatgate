// Package testotel records traces and metrics in memory. Only tests import it.
package testotel

import (
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// OpenTelemetry's providers are global, so the tests of a package share one
// recording. Look for your own ids in it, or compare before and after.
var start = sync.OnceValues(func() (*tracetest.SpanRecorder, *metric.ManualReader) {
	spans, reader := tracetest.NewSpanRecorder(), metric.NewManualReader()
	otel.SetTracerProvider(trace.NewTracerProvider(trace.WithSpanProcessor(spans)))
	otel.SetMeterProvider(metric.NewMeterProvider(metric.WithReader(reader)))
	return spans, reader
})

// Start begins recording. Call it before the code under test creates anything.
func Start() { start() }

// Spans returns the finished spans that have all the given attributes.
func Spans(attrs ...attribute.KeyValue) []trace.ReadOnlySpan {
	recorder, _ := start()
	return slices.DeleteFunc(recorder.Ended(), func(s trace.ReadOnlySpan) bool {
		return !hasAll(attribute.NewSet(s.Attributes()...), attrs)
	})
}

// Value adds up a metric over everything that has the given attributes. For a
// histogram it is the number of measurements. found is false without any.
func Value(t *testing.T, name string, attrs ...attribute.KeyValue) (value float64, found bool) {
	t.Helper()
	_, reader := start()
	var all metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &all))
	add := func(set attribute.Set, v float64) {
		if hasAll(set, attrs) {
			value, found = value+v, true
		}
	}
	for _, scope := range all.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range data.DataPoints {
					add(p.Attributes, float64(p.Value))
				}
			case metricdata.Gauge[int64]:
				for _, p := range data.DataPoints {
					add(p.Attributes, float64(p.Value))
				}
			case metricdata.Gauge[float64]:
				for _, p := range data.DataPoints {
					add(p.Attributes, p.Value)
				}
			case metricdata.Histogram[float64]:
				for _, p := range data.DataPoints {
					add(p.Attributes, float64(p.Count))
				}
			default:
				t.Fatalf("testotel can't read %s, a %T", name, data)
			}
		}
	}
	return value, found
}

func hasAll(set attribute.Set, attrs []attribute.KeyValue) bool {
	for _, want := range attrs {
		if got, ok := set.Value(want.Key); !ok || got != want.Value {
			return false
		}
	}
	return true
}
