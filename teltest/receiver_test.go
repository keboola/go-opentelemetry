package teltest_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/keboola/go-opentelemetry/telhttp"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/trace"
	tracev1 "go.opentelemetry.io/proto/slim/otlp/trace/v1"
)

func setenv(t *testing.T, env []string) {
	t.Helper()

	for _, entry := range env {
		name, value, found := strings.Cut(entry, "=")
		require.True(t, found, entry)
		t.Setenv(name, value)
	}
}

func spanNamed(spans []*tracev1.Span, name string) *tracev1.Span {
	for _, span := range spans {
		if span.GetName() == name {
			return span
		}
	}
	return nil
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestReceiver_GetsTheSpansAndMetricsOfARealInit(t *testing.T) {
	receiver := teltest.NewReceiver(t)
	setenv(t, receiver.Env())

	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)
	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()
	require.NoError(t, tel.Shutdown(t.Context()))

	require.NotNil(t, spanNamed(receiver.Spans(), "operation"))
	names := make([]string, 0, 8)
	for _, metric := range receiver.Metrics() {
		names = append(names, metric.GetName())
	}
	assert.Contains(t, names, "go.goroutine.count")
	assert.NotContains(t, names, "go.schedule.duration")
}

// The shape of the export test of a service: the real handler, the real Init, the receiver.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestReceiver_ExportTestOfAHandler(t *testing.T) {
	receiver := teltest.NewReceiver(t)
	setenv(t, receiver.Env())
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)
	handler := telhttp.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/items", nil)
	req.Header.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	require.NoError(t, tel.Shutdown(t.Context()))

	require.Len(t, receiver.Spans(), 1)
	span := receiver.Spans()[0]
	assert.Equal(t, tracev1.Span_SPAN_KIND_SERVER, span.GetKind())
	assert.Equal(t, "0af7651916cd43dd8448eb211c80319c", trace.TraceID(span.GetTraceId()).String())
	assert.Equal(t, "b7ad6b7169203331", trace.SpanID(span.GetParentSpanId()).String())
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestReceiver_RootClientSpansAreNotSent(t *testing.T) {
	receiver := teltest.NewReceiver(t)
	setenv(t, receiver.Env())
	tel, err := telemetry.Init(t.Context())
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "call", trace.WithSpanKind(trace.SpanKindClient))
	span.End()
	require.NoError(t, tel.Shutdown(t.Context()))

	assert.Empty(t, receiver.Spans())
}

func TestReceiver_AnswersABrokenBodyWithBadRequest(t *testing.T) {
	t.Parallel()

	receiver := teltest.NewReceiver(t)
	var endpoint string
	for _, entry := range receiver.Env() {
		if value, found := strings.CutPrefix(entry, "OTEL_EXPORTER_OTLP_ENDPOINT="); found {
			endpoint = value
		}
	}
	require.NotEmpty(t, endpoint)

	for _, path := range []string{"/v1/traces", "/v1/metrics"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint+path, bytes.NewReader([]byte("not protobuf \xff")))
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, path)
	}
	assert.Empty(t, receiver.Spans())
	assert.Empty(t, receiver.Metrics())
}
