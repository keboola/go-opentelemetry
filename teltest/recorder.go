// Package teltest helps tests of a service see the spans it makes.
package teltest

import (
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Recorder holds the spans that were ended.
type Recorder struct {
	exporter *tracetest.InMemoryExporter
}

// NewRecorder calls Init with an in-memory exporter. The global tracer provider and propagator are restored, and
// the telemetry is shut down, when the test ends. Because Init sets the globals, tests that use it must not run in
// parallel.
func NewRecorder(tb testing.TB) (*telemetry.Telemetry, *Recorder) {
	tb.Helper()

	// Init reads these variables, so the env of the test process must not change what a test sees.
	for _, name := range []string{"OTEL_SDK_DISABLED", "OTEL_TRACES_SAMPLER", "OTEL_PROPAGATORS"} {
		tb.Setenv(name, "")
	}

	tracerProvider := otel.GetTracerProvider()
	propagator := otel.GetTextMapPropagator()

	exporter := tracetest.NewInMemoryExporter()
	tel, err := telemetry.Init(tb.Context(), telemetry.WithExporter(exporter))
	if err != nil {
		tb.Fatalf("telemetry init: %v", err)
	}
	tb.Cleanup(func() {
		_ = tel.Shutdown(tb.Context())
		otel.SetTracerProvider(tracerProvider)
		otel.SetTextMapPropagator(propagator)
	})

	return tel, &Recorder{exporter: exporter}
}

// Spans returns the ended spans in the order they ended.
func (r *Recorder) Spans() []sdktrace.ReadOnlySpan {
	snapshots := r.exporter.GetSpans().Snapshots()
	spans := make([]sdktrace.ReadOnlySpan, len(snapshots))
	copy(spans, snapshots)
	return spans
}

// ByName returns the ended spans with the given name.
func (r *Recorder) ByName(name string) []sdktrace.ReadOnlySpan {
	var spans []sdktrace.ReadOnlySpan
	for _, span := range r.Spans() {
		if span.Name() == name {
			spans = append(spans, span)
		}
	}
	return spans
}
