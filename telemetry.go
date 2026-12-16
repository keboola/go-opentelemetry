// Package telemetry sets up OpenTelemetry tracing for Keboola Go services.
package telemetry

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

const shutdownTimeout = 5 * time.Second

var errShutdownTimeout = errors.New("telemetry shutdown timed out")

// Telemetry owns the tracer provider built by Init.
type Telemetry struct {
	tracerProvider trace.TracerProvider
	shutdown       func(ctx context.Context) error
}

// Option changes how Init builds the SDK.
type Option func(*config)

type config struct {
	exporter   sdktrace.SpanExporter
	processors []sdktrace.SpanProcessor
}

// WithExporter replaces the OTLP exporter. Spans are exported synchronously when they end.
func WithExporter(exporter sdktrace.SpanExporter) Option {
	return func(c *config) { c.exporter = exporter }
}

// WithSpanProcessor registers a processor that runs before the exporter for every span.
func WithSpanProcessor(processor sdktrace.SpanProcessor) Option {
	return func(c *config) { c.processors = append(c.processors, processor) }
}

// Init builds the tracer provider from the OTEL_* environment, with the package defaults, and sets the global
// tracer provider and propagator. With OTEL_SDK_DISABLED=true no span is made, but the propagator is still set.
func Init(ctx context.Context, opts ...Option) (*Telemetry, error) {
	var cfg config
	for _, opt := range opts {
		opt(&cfg)
	}

	propagator, err := newPropagator(os.Getenv("OTEL_PROPAGATORS"))
	if err != nil {
		return nil, err
	}
	otel.SetTextMapPropagator(propagator)

	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		provider := noop.NewTracerProvider()
		otel.SetTracerProvider(provider)
		return &Telemetry{tracerProvider: provider, shutdown: func(context.Context) error { return nil }}, nil
	}

	res, err := resource.Merge(resource.Default(), resource.Environment())
	if err != nil {
		return nil, err
	}

	providerOpts := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	if cfg.exporter == nil {
		cfg.exporter, err = otlptracehttp.New(ctx, otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}))
		if err != nil {
			return nil, err
		}
		providerOpts = append(providerOpts, sdktrace.WithBatcher(cfg.exporter))
	} else {
		providerOpts = append(providerOpts, sdktrace.WithSyncer(cfg.exporter))
	}
	for _, processor := range cfg.processors {
		providerOpts = append(providerOpts, sdktrace.WithSpanProcessor(processor))
	}
	if os.Getenv("OTEL_TRACES_SAMPLER") == "" {
		providerOpts = append(providerOpts, sdktrace.WithSampler(sdktrace.AlwaysSample()))
	}

	provider := sdktrace.NewTracerProvider(providerOpts...)
	otel.SetTracerProvider(provider)

	return &Telemetry{tracerProvider: provider, shutdown: provider.Shutdown}, nil
}

// TracerProvider returns the provider that Init set as the global one.
func (t *Telemetry) TracerProvider() trace.TracerProvider {
	return t.tracerProvider
}

// Shutdown flushes and stops the exporters. It ignores the cancellation of ctx, and it is bounded to five seconds
// when ctx has no deadline, or its deadline has already passed.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	ctx, cancel := shutdownContext(ctx)
	defer cancel()

	return t.shutdown(ctx)
}

func shutdownContext(ctx context.Context) (context.Context, context.CancelFunc) {
	detached := context.WithoutCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) > 0 {
		return context.WithDeadlineCause(detached, deadline, errShutdownTimeout)
	}
	return context.WithTimeoutCause(detached, shutdownTimeout, errShutdownTimeout)
}
