package teltest_test

import (
	"errors"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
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

// TestJobsDone is the test of the metric shown in the README.
//
//nolint:paralleltest // NewRecorder sets the global providers and propagator.
func TestJobsDone(t *testing.T) {
	tel, recorder := teltest.NewRecorder(t)

	counter, err := tel.MeterProvider().Meter("my-service").Int64Counter("jobs.done")
	require.NoError(t, err)
	counter.Add(t.Context(), 2)

	metric, ok := recorder.Metric("jobs.done")
	require.True(t, ok)
	sum, ok := metric.Data.(metricdata.Sum[int64])
	require.True(t, ok)
	assert.Equal(t, int64(2), sum.DataPoints[0].Value)
}
