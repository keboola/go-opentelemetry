package teltest_test

import (
	"errors"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/codes"
)

// TestLoad is the test shown in the README.
//
//nolint:paralleltest // NewRecorder sets the global tracer provider and propagator.
func TestLoad(t *testing.T) {
	tel, recorder := teltest.NewRecorder(t)

	_, span := tel.TracerProvider().Tracer("my-service").Start(t.Context(), "load")
	err := errors.New("boom")
	telemetry.End(span, &err)

	spans := recorder.ByName("load")
	require.Len(t, spans, 1)
	assert.Equal(t, codes.Error, spans[0].Status().Code)
}
