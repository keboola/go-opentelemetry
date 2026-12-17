// Package telhttp instruments HTTP servers and clients with the providers and the propagator that telemetry.Init sets.
package telhttp

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Option changes how Handler instruments requests.
type Option func(*config)

type config struct {
	excludedPaths []string
	public        bool
}

// WithExcludedPaths makes no span for the requests to these exact paths, for example the health check.
func WithExcludedPaths(paths ...string) Option {
	return func(c *config) { c.excludedPaths = append(c.excludedPaths, paths...) }
}

// WithPublicEndpoint makes the span of every request a new root that links the incoming trace, instead of continuing
// it. Use it where a caller outside the platform must not choose the trace.
func WithPublicEndpoint() Option {
	return func(c *config) { c.public = true }
}

// Handler makes a SERVER span for every request and continues the trace of its headers. The span is named after the
// method and the route of an http.ServeMux pattern. For other routers, call SetRoute after the routing. A panic of the
// handler sets the status of the span to ERROR, and then panics again.
//
// Call Handler after telemetry.Init. The handler makes no HTTP metrics, because the platform collector takes only the
// Go runtime metrics.
func Handler(h http.Handler, opts ...Option) http.Handler {
	var cfg config
	for _, opt := range opts {
		opt(&cfg)
	}

	otelOpts := []otelhttp.Option{
		otelhttp.WithMeterProvider(metricnoop.NewMeterProvider()),
		otelhttp.WithRouteTracking(),
	}
	if len(cfg.excludedPaths) > 0 {
		otelOpts = append(otelOpts, otelhttp.WithFilter(func(r *http.Request) bool {
			return !slices.Contains(cfg.excludedPaths, r.URL.Path)
		}))
	}
	if cfg.public {
		otelOpts = append(otelOpts, otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true }))
	}

	return otelhttp.NewHandler(markPanic(otelhttp.RouteMiddleware(h)), "server", otelOpts...)
}

// markPanic sets the status of the SERVER span to ERROR when the handler panics. The SDK records the exception event
// when the span ends.
func markPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			if recovered != http.ErrAbortHandler { //nolint:errorlint // the handler aborts with this exact value
				trace.SpanFromContext(r.Context()).SetStatus(codes.Error, "panic")
			}
			panic(recovered)
		}()
		next.ServeHTTP(w, r)
	})
}

// SetRoute names the SERVER span of the request after its method and the route, for example "GET /items/{id}", and
// sets http.route. Call it from a router that knows the route only after the routing. It does nothing when ctx has no
// recording span.
func SetRoute(ctx context.Context, route string) {
	span := trace.SpanFromContext(ctx)
	if !span.IsRecording() {
		return
	}

	span.SetAttributes(attribute.String("http.route", route))
	if readable, ok := span.(sdktrace.ReadOnlySpan); ok {
		if method, _, _ := strings.Cut(readable.Name(), " "); method != "" {
			span.SetName(method + " " + route)
		}
	}
}

// Transport makes a CLIENT span for every request and sends the trace headers of the global propagator. A request
// without a parent span makes no span and sends no trace headers. The transport makes no HTTP metrics. A nil base
// means http.DefaultTransport.
//
// It has the type of client-go rest.Config.WrapTransport. Use it for a client that has no tracing of its own.
func Transport(base http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(base, otelhttp.WithMeterProvider(metricnoop.NewMeterProvider()))
}
