package teltest_test

import (
	"testing"

	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
)

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestNewRecorder_SeesEndedSpans(t *testing.T) {
	tel, recorder := teltest.NewRecorder(t)

	_, first := tel.TracerProvider().Tracer("test").Start(t.Context(), "first")
	first.End()
	_, second := otel.Tracer("test").Start(t.Context(), "second")
	second.End()

	require.Len(t, recorder.Spans(), 2)
	assert.Equal(t, "first", recorder.Spans()[0].Name())
	assert.Equal(t, "second", recorder.Spans()[1].Name())
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestNewRecorder_ByName(t *testing.T) {
	tel, recorder := teltest.NewRecorder(t)

	for _, name := range []string{"a", "b", "a"} {
		_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), name)
		span.End()
	}

	assert.Len(t, recorder.ByName("a"), 2)
	assert.Len(t, recorder.ByName("b"), 1)
	assert.Empty(t, recorder.ByName("c"))
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestNewRecorder_RestoresGlobalsOnCleanup(t *testing.T) {
	tracerBefore := otel.GetTracerProvider()
	propagatorBefore := otel.GetTextMapPropagator()

	t.Run("recorder", func(t *testing.T) {
		teltest.NewRecorder(t)
		assert.NotEqual(t, tracerBefore, otel.GetTracerProvider())
	})

	assert.Equal(t, tracerBefore, otel.GetTracerProvider())
	assert.Equal(t, propagatorBefore, otel.GetTextMapPropagator())
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestNewRecorder_IgnoresTheEnvOfTheTestProcess(t *testing.T) {
	t.Setenv("OTEL_SDK_DISABLED", "true")
	t.Setenv("OTEL_TRACES_SAMPLER", "always_off")
	t.Setenv("OTEL_PROPAGATORS", "baggage")

	tel, recorder := teltest.NewRecorder(t)
	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.End()

	assert.Len(t, recorder.Spans(), 1)
}
