package telemetry

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
)

// newMeterProvider builds the meter provider for OTEL_METRICS_EXPORTER: `otlp` (the default) or `none`.
//
// It starts the Go runtime metrics, but it does not register `runtime.NewProducer`. The producer adds
// `go.schedule.duration`, a histogram with 163 buckets, and the views of the SDK cannot change what a producer returns.
func newMeterProvider(
	ctx context.Context,
	cfg config,
	res *resource.Resource,
) (metric.MeterProvider, func(context.Context) error, error) {
	exporter := strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_METRICS_EXPORTER")))
	if exporter != "" && exporter != "otlp" && exporter != valueNone {
		return nil, nil, errors.New("unsupported OTEL_METRICS_EXPORTER value " + strconv.Quote(exporter))
	}

	reader := cfg.metricReader
	if reader == nil {
		if exporter == valueNone {
			return metricnoop.NewMeterProvider(), func(context.Context) error { return nil }, nil
		}
		var err error
		if reader, err = newPeriodicReader(ctx); err != nil {
			return nil, nil, err
		}
	}

	provider := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(reader))
	if err := runtime.Start(runtime.WithMeterProvider(provider)); err != nil {
		_ = provider.Shutdown(ctx)
		return nil, nil, err
	}

	return provider, provider.Shutdown, nil
}

func newPeriodicReader(ctx context.Context) (sdkmetric.Reader, error) {
	exporter, err := otlpmetrichttp.New(
		ctx,
		otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{Enabled: false}),
	)
	if err != nil {
		return nil, err
	}

	return sdkmetric.NewPeriodicReader(exporter), nil
}
