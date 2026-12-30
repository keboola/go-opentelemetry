package telhttp_test

import (
	"context"
	"net/http"
	"runtime"
	"testing"
	"weak"

	"github.com/keboola/go-opentelemetry/telhttp"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
)

// The context of a request can live longer than the request, in a goroutine that goes on with the work. It must not
// keep the request, and with it an uploaded file, in memory.
//
//nolint:paralleltest // NewRecorder sets the global tracer provider and propagator.
func TestHandler_ContextDoesNotKeepTheRequestInMemory(t *testing.T) {
	for name, opts := range map[string][]telhttp.Option{
		"internal": nil,
		"public":   {telhttp.WithPublicEndpoint()},
	} {
		t.Run(name, func(t *testing.T) {
			teltest.NewRecorder(t)

			var ctx context.Context
			var request weak.Pointer[http.Request]
			handler := telhttp.Handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				ctx, request = r.Context(), weak.Make(r)
			}), opts...)

			serve(t, handler, http.MethodPost, "/upload")
			runtime.GC()

			assert.Nil(t, request.Value())
			runtime.KeepAlive(ctx)
		})
	}
}
