package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "github.com/keboola/go-opentelemetry"

// StartUnit starts the root span of one unit of work of a worker, a loop or a CronJob. The span never has the
// context as its parent, so a long-lived loop context does not become the parent of every unit. Its kind is INTERNAL,
// unless opts say otherwise, for example trace.WithSpanKind(trace.SpanKindConsumer).
//
// The returned function ends the span. Like End, it records the error that err points to. When the unit panics, it
// records the panic, sets the status to ERROR and panics again.
//
//	ctx, end := telemetry.StartUnit(ctx, "process job")
//	defer end(&err)
func StartUnit(ctx context.Context, name string, opts ...trace.SpanStartOption) (context.Context, func(err *error)) {
	opts = append([]trace.SpanStartOption{trace.WithNewRoot()}, opts...)
	ctx, span := otel.Tracer(tracerName).Start(ctx, name, opts...)

	return ctx, func(err *error) {
		if recovered := recover(); recovered != nil {
			endPanicked(span, recovered)
			panic(recovered)
		}
		End(span, err)
	}
}
