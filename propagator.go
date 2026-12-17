package telemetry

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"go.opentelemetry.io/contrib/propagators/b3"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const defaultPropagators = "b3multi,tracecontext"

// newPropagator maps the names of OTEL_PROPAGATORS to propagators. TraceContext always goes last: the composite
// propagator runs every Extract in order and the last valid one wins, and only TraceContext reads `tracestate`.
func newPropagator(names string) (propagation.TextMapPropagator, error) {
	if strings.TrimSpace(names) == "" {
		names = defaultPropagators
	}

	var propagators []propagation.TextMapPropagator
	traceContext := false
	for name := range strings.SplitSeq(names, ",") {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "tracecontext":
			traceContext = true
		case "b3":
			propagators = append(propagators, validSpanOnly{b3.New(b3.WithInjectEncoding(b3.B3SingleHeader))})
		case "b3multi":
			propagators = append(propagators, validSpanOnly{b3.New(b3.WithInjectEncoding(b3.B3MultipleHeader))})
		case valueNone:
		default:
			return nil, errors.New("unsupported OTEL_PROPAGATORS value " + strconv.Quote(strings.TrimSpace(name)))
		}
	}
	if traceContext {
		propagators = append(propagators, propagation.TraceContext{})
	}

	return propagation.NewCompositeTextMapPropagator(propagators...), nil
}

// validSpanOnly injects nothing when ctx has no valid span. B3 would otherwise send `X-B3-Sampled: 0` (or `b3: 0`),
// which a receiver can read as "do not sample".
type validSpanOnly struct {
	propagation.TextMapPropagator
}

func (p validSpanOnly) Inject(ctx context.Context, carrier propagation.TextMapCarrier) {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return
	}
	p.TextMapPropagator.Inject(ctx, carrier)
}
