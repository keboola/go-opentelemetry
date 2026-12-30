package telhttp

import (
	"context"
	"strings"

	"go.opentelemetry.io/otel/propagation"
)

// withoutDebugFlag extracts the trace of a caller without the B3 debug flag. The B3 propagator keeps the flag in the
// context, from where it goes on to every service that this one calls.
type withoutDebugFlag struct{ propagation.TextMapPropagator }

func (p withoutDebugFlag) Extract(ctx context.Context, carrier propagation.TextMapCarrier) context.Context {
	return p.TextMapPropagator.Extract(ctx, noDebugCarrier{carrier})
}

// noDebugCarrier reads a debug request as a sampled one.
type noDebugCarrier struct{ propagation.TextMapCarrier }

func (c noDebugCarrier) Get(key string) string {
	switch strings.ToLower(key) {
	case "x-b3-flags":
		return ""
	case "x-b3-sampled":
		if c.TextMapCarrier.Get("x-b3-flags") == "1" {
			return "1"
		}
	case "b3":
		fields := strings.Split(c.TextMapCarrier.Get(key), "-")
		for i, field := range fields {
			if field == "d" {
				fields[i] = "1"
			}
		}

		return strings.Join(fields, "-")
	}

	return c.TextMapCarrier.Get(key)
}
