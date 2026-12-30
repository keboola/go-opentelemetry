package telhttp_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/keboola/go-opentelemetry/telhttp"
	"github.com/keboola/go-opentelemetry/teltest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// headersSentOn returns the headers of the request that a handler behind Handler sends to another service.
func headersSentOn(t *testing.T, opts []telhttp.Option, headers ...string) http.Header {
	t.Helper()

	var received http.Header
	next := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received = r.Header }))
	t.Cleanup(next.Close)

	client := &http.Client{Transport: telhttp.Transport(nil)}
	serve(t, telhttp.Handler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, next.URL, nil)
		require.NoError(t, err)
		response, err := client.Do(request)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
	}), opts...), http.MethodGet, "/items", headers...)

	return received
}

// The B3 propagator keeps the debug flag of a request in the context, also without the ids of the caller.
func debugHeaders() map[string][]string {
	return map[string][]string{
		"multiple headers":            {"X-B3-TraceId", traceID, "X-B3-SpanId", parentID, "X-B3-Flags", "1"},
		"multiple headers, flag only": {"X-B3-Flags", "1"},
		"single header":               {"b3", traceID + "-" + parentID + "-d"},
		"single header, flag only":    {"b3", "d"},
	}
}

//nolint:paralleltest // NewRecorder sets the global tracer provider and propagator.
func TestHandler_PublicEndpointDoesNotSendTheDebugFlagOfTheCaller(t *testing.T) {
	for name, headers := range debugHeaders() {
		t.Run(name, func(t *testing.T) {
			teltest.NewRecorder(t)

			received := headersSentOn(t, []telhttp.Option{telhttp.WithPublicEndpoint()}, headers...)

			assert.Empty(t, received.Get("X-B3-Flags"))
			assert.Equal(t, "1", received.Get("X-B3-Sampled"))
			assert.NotEmpty(t, received.Get("X-B3-TraceId"))
			assert.NotEqual(t, traceID, received.Get("X-B3-TraceId"))
		})
	}
}

//nolint:paralleltest // NewRecorder sets the global tracer provider and propagator.
func TestHandler_PublicEndpointLinksTheTraceOfADebugRequest(t *testing.T) {
	_, recorder := teltest.NewRecorder(t)

	serve(t, telhttp.Handler(ok(), telhttp.WithPublicEndpoint()), http.MethodGet, "/items", "b3", traceID+"-"+parentID+"-d")

	require.Len(t, recorder.Spans(), 1)
	require.Len(t, recorder.Spans()[0].Links(), 1)
	assert.Equal(t, traceID, recorder.Spans()[0].Links()[0].SpanContext.TraceID().String())
}

//nolint:paralleltest // NewRecorder sets the global tracer provider and propagator.
func TestHandler_InternalEndpointKeepsTheDebugFlag(t *testing.T) {
	teltest.NewRecorder(t)

	received := headersSentOn(t, nil, "X-B3-TraceId", traceID, "X-B3-SpanId", parentID, "X-B3-Flags", "1")

	assert.Equal(t, "1", received.Get("X-B3-Flags"))
}
