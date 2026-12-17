package telemetry_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

const (
	traceparentHeader = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	tracestateHeader  = "dd=s:1;t.dm:-0"
	traceIDHex        = "0af7651916cd43dd8448eb211c80319c"
)

// initRecording calls Init with an in-memory exporter.
func initRecording(t *testing.T) (*telemetry.Telemetry, *tracetest.InMemoryExporter) {
	t.Helper()

	// Run without the real endpoint of a developer machine, and without metrics.
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")

	exporter := tracetest.NewInMemoryExporter()
	tel, err := telemetry.Init(t.Context(), telemetry.WithExporter(exporter))
	require.NoError(t, err)
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })

	return tel, exporter
}

func extract(headers map[string]string) trace.SpanContext {
	carrier := propagation.HeaderCarrier{}
	for key, value := range headers {
		carrier.Set(key, value)
	}
	ctx := otel.GetTextMapPropagator().Extract(context.Background(), carrier)
	return trace.SpanContextFromContext(ctx)
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_SetsGlobalTracerProvider(t *testing.T) {
	_, exporter := initRecording(t)

	_, span := otel.Tracer("test").Start(t.Context(), "operation")
	span.End()

	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	assert.Equal(t, "operation", spans[0].Name)
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_TracerProviderIsTheGlobalOne(t *testing.T) {
	tel, exporter := initRecording(t)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()

	assert.Len(t, exporter.GetSpans(), 1)
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_DefaultPropagatorsInjectB3AndTraceContext(t *testing.T) {
	tel, _ := initRecording(t)

	ctx, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	defer span.End()

	headers := propagation.HeaderCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)

	assert.Equal(t, span.SpanContext().TraceID().String(), headers.Get("X-B3-TraceId"))
	assert.NotEmpty(t, headers.Get("traceparent"))
	assert.Empty(t, headers.Get("baggage"))
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_DefaultPropagatorsExtractTraceContextWithTraceState(t *testing.T) {
	initRecording(t)

	sc := extract(map[string]string{"traceparent": traceparentHeader, "tracestate": tracestateHeader})

	assert.Equal(t, traceIDHex, sc.TraceID().String())
	assert.Equal(t, tracestateHeader, sc.TraceState().String())
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_DefaultPropagatorsExtractB3(t *testing.T) {
	initRecording(t)

	sc := extract(map[string]string{
		"X-B3-TraceId": traceIDHex,
		"X-B3-SpanId":  "b7ad6b7169203331",
		"X-B3-Sampled": "1",
	})

	assert.True(t, sc.IsValid())
	assert.Equal(t, traceIDHex, sc.TraceID().String())
}

func TestInit_TraceContextIsLastWhateverTheEnvOrder(t *testing.T) {
	t.Setenv("OTEL_PROPAGATORS", "tracecontext,b3multi")
	initRecording(t)

	sc := extract(map[string]string{
		"traceparent":  traceparentHeader,
		"tracestate":   tracestateHeader,
		"X-B3-TraceId": "11111111111111111111111111111111",
		"X-B3-SpanId":  "2222222222222222",
		"X-B3-Sampled": "1",
	})

	assert.Equal(t, traceIDHex, sc.TraceID().String())
	assert.Equal(t, tracestateHeader, sc.TraceState().String())
}

func TestInit_PropagatorsInjectNothingWithoutValidSpan(t *testing.T) {
	for _, names := range []string{"", "b3", "b3multi", "tracecontext,b3multi"} {
		t.Run("OTEL_PROPAGATORS="+names, func(t *testing.T) {
			t.Setenv("OTEL_PROPAGATORS", names)
			initRecording(t)

			headers := propagation.HeaderCarrier{}
			otel.GetTextMapPropagator().Inject(t.Context(), headers)

			assert.Empty(t, headers)
		})
	}
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_B3InjectsAnUnsampledValidSpan(t *testing.T) {
	initRecording(t)
	ctx := trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1},
		SpanID:  trace.SpanID{2},
	}))

	headers := propagation.HeaderCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)

	assert.Equal(t, "0", headers.Get("X-B3-Sampled"))
	assert.NotEmpty(t, headers.Get("X-B3-TraceId"))
}

func TestInit_PropagatorsFromEnv(t *testing.T) {
	t.Setenv("OTEL_PROPAGATORS", "tracecontext")
	tel, _ := initRecording(t)

	ctx, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	defer span.End()

	headers := propagation.HeaderCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)

	assert.NotEmpty(t, headers.Get("traceparent"))
	assert.Empty(t, headers.Get("X-B3-TraceId"))
}

func TestInit_PropagatorNamesAreNotCaseSensitive(t *testing.T) {
	t.Setenv("OTEL_PROPAGATORS", " TraceContext , B3Multi ")
	tel, _ := initRecording(t)

	ctx, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	defer span.End()

	headers := propagation.HeaderCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, headers)

	assert.NotEmpty(t, headers.Get("traceparent"))
	assert.NotEmpty(t, headers.Get("X-B3-TraceId"))
}

func TestInit_UnknownPropagatorIsAnError(t *testing.T) {
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	t.Setenv("OTEL_PROPAGATORS", "tracecontext,baggage")

	_, err := telemetry.Init(t.Context(), telemetry.WithExporter(tracetest.NewInMemoryExporter()))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "baggage")
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_SamplerIsAlwaysOnWhenEnvIsEmpty(t *testing.T) {
	tel, exporter := initRecording(t)

	parent := extract(map[string]string{
		"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-00",
	})
	ctx := trace.ContextWithRemoteSpanContext(t.Context(), parent)
	_, span := tel.TracerProvider().Tracer("test").Start(ctx, "operation")
	span.End()

	assert.Len(t, exporter.GetSpans(), 1)
}

func TestInit_SamplerFromEnvWins(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER", "always_off")
	tel, exporter := initRecording(t)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()

	assert.Empty(t, exporter.GetSpans())
}

func TestInit_ResourceFromEnv(t *testing.T) {
	t.Setenv("OTEL_SERVICE_NAME", "example-service")
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "deployment.environment.name=dev")
	tel, exporter := initRecording(t)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()

	spans := exporter.GetSpans().Snapshots()
	require.Len(t, spans, 1)
	attrs := map[string]string{}
	for _, kv := range spans[0].Resource().Attributes() {
		attrs[string(kv.Key)] = kv.Value.String()
	}
	assert.Equal(t, "example-service", attrs["service.name"])
	assert.Equal(t, "dev", attrs["deployment.environment.name"])
	assert.NotContains(t, attrs, "process.command_args")
	assert.NotContains(t, attrs, "host.name")
}

func TestInit_SDKDisabled_NoSpansButPropagatorIsSet(t *testing.T) {
	t.Setenv("OTEL_SDK_DISABLED", "true")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	exporter := tracetest.NewInMemoryExporter()
	tel, err := telemetry.Init(t.Context(), telemetry.WithExporter(exporter))
	require.NoError(t, err)
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	sc := extract(map[string]string{"traceparent": traceparentHeader})

	assert.False(t, span.SpanContext().IsValid())
	assert.Empty(t, exporter.GetSpans())
	assert.Equal(t, traceIDHex, sc.TraceID().String())
	require.NoError(t, tel.Shutdown(t.Context()))
}

type recordingProcessor struct {
	started atomic.Int32
}

func (p *recordingProcessor) OnStart(context.Context, sdktrace.ReadWriteSpan) { p.started.Add(1) }
func (p *recordingProcessor) OnEnd(sdktrace.ReadOnlySpan)                     {}
func (p *recordingProcessor) Shutdown(context.Context) error                  { return nil }
func (p *recordingProcessor) ForceFlush(context.Context) error                { return nil }

func TestInit_WithSpanProcessor(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	processor := &recordingProcessor{}
	tel, err := telemetry.Init(
		t.Context(),
		telemetry.WithExporter(tracetest.NewInMemoryExporter()),
		telemetry.WithSpanProcessor(processor),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()

	assert.Equal(t, int32(1), processor.started.Load())
}

// receiver is a collector stand-in: it counts the exports it gets per path and answers with a fixed status.
type receiver struct {
	mu       sync.Mutex
	requests map[string]int
	bodies   map[string]string
}

func (r *receiver) count(path string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.requests[path]
}

func (r *receiver) body(path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.bodies[path]
}

func otlpReceiver(t *testing.T, status int) *receiver {
	t.Helper()

	r := &receiver{requests: map[string]int{}, bodies: map[string]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.requests[req.URL.Path]++
		r.bodies[req.URL.Path] += string(body)
		r.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)

	return r
}

//nolint:paralleltest // Init sets the global tracer and meter providers.
func TestInit_ExportsOverOTLPHTTP_ShutdownFlushes(t *testing.T) {
	receiver := otlpReceiver(t, http.StatusOK)
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	require.NoError(t, tel.Shutdown(t.Context()))

	assert.Equal(t, 1, receiver.count("/v1/traces"))
}

//nolint:paralleltest // Init sets the global tracer and meter providers.
func TestInit_ShutdownFlushesWhenTheDeadlineOfTheCallerHasPassed(t *testing.T) {
	receiver := otlpReceiver(t, http.StatusOK)
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	expired, cancel := context.WithDeadlineCause(t.Context(), time.Now().Add(-time.Second), errors.New("test"))
	defer cancel()
	require.NoError(t, tel.Shutdown(expired))

	assert.Equal(t, 1, receiver.count("/v1/traces"))
	assert.Equal(t, 1, receiver.count("/v1/metrics"))
}

// hangingTraceReceiver answers /v1/metrics at once and never answers /v1/traces.
func hangingTraceReceiver(t *testing.T) *receiver {
	t.Helper()

	r := &receiver{requests: map[string]int{}, bodies: map[string]string{}}
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v1/traces" {
			select {
			case <-release:
			case <-req.Context().Done():
			}
			return
		}
		r.mu.Lock()
		r.requests[req.URL.Path]++
		r.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)

	return r
}

// The two exporters share one time budget. A trace endpoint that hangs must not use it all before the metrics start.
//
//nolint:paralleltest // Init sets the global tracer and meter providers.
func TestInit_ShutdownSendsTheMetricsWhenTheTraceEndpointHangs(t *testing.T) {
	receiver := hangingTraceReceiver(t)
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	ctx, cancel := context.WithTimeoutCause(t.Context(), time.Second, errors.New("test"))
	defer cancel()
	err = tel.Shutdown(ctx)

	require.Error(t, err, "the trace export cannot finish")
	assert.Equal(t, 1, receiver.count("/v1/metrics"))
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_ShutdownFlushesWithCancelledContext(t *testing.T) {
	receiver := otlpReceiver(t, http.StatusOK)
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	cancelled, cancel := context.WithCancelCause(t.Context())
	cancel(errors.New("test"))
	require.NoError(t, tel.Shutdown(cancelled))

	assert.Equal(t, 1, receiver.count("/v1/traces"))
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestInit_ExportIsNotRetried(t *testing.T) {
	receiver := otlpReceiver(t, http.StatusServiceUnavailable)
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	start := time.Now()
	_ = tel.Shutdown(t.Context())

	assert.Equal(t, 1, receiver.count("/v1/traces"))
	assert.Less(t, time.Since(start), 3*time.Second, "a retry would wait until the shutdown bound")
}
