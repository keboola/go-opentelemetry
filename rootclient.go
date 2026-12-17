package telemetry

import (
	"context"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// rootClientProvider makes no CLIENT span that has no parent. Such a span would start a trace that only the
// outgoing call knows about, and its context would be sent in the headers of that call.
type rootClientProvider struct {
	trace.TracerProvider
}

func (p rootClientProvider) Tracer(name string, opts ...trace.TracerOption) trace.Tracer {
	return rootClientTracer{p.TracerProvider.Tracer(name, opts...)}
}

type rootClientTracer struct {
	trace.Tracer
}

// Start returns a non-recording span and a context with an invalid span context for a CLIENT span without a parent.
// Propagators inject nothing from that context.
func (t rootClientTracer) Start(
	ctx context.Context,
	name string,
	opts ...trace.SpanStartOption,
) (context.Context, trace.Span) {
	cfg := trace.NewSpanStartConfig(opts...)
	if cfg.SpanKind() == trace.SpanKindClient && (cfg.NewRoot() || !trace.SpanContextFromContext(ctx).IsValid()) {
		ctx = trace.ContextWithSpanContext(ctx, trace.SpanContext{})
		return ctx, trace.SpanFromContext(ctx)
	}

	return t.Tracer.Start(ctx, name, opts...)
}

// guardedExporter is the last step before the exporter. It drops the CLIENT spans without a parent that a tracer
// of the raw SDK provider made, for example one taken from span.TracerProvider().
type guardedExporter struct {
	sdktrace.SpanExporter
}

func (e guardedExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	kept := make([]sdktrace.ReadOnlySpan, 0, len(spans))
	for _, span := range spans {
		if span.SpanKind() == trace.SpanKindClient && !span.Parent().IsValid() {
			continue
		}
		kept = append(kept, span)
	}
	if len(kept) == 0 {
		return nil
	}

	return e.SpanExporter.ExportSpans(ctx, kept)
}
