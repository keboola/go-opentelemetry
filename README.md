# go-opentelemetry

OpenTelemetry setup for Keboola Go services. One call, `Init`, builds the tracer provider from the standard `OTEL_*`
environment variables, with defaults that match the rest of the platform, and sets the global tracer provider and
propagator.

The module has its own `go.mod` and does not import any other Keboola package.

## Install

```sh
go get github.com/keboola/go-opentelemetry
```

```go
import telemetry "github.com/keboola/go-opentelemetry"
```

## Start and stop

Call `Init` once in `main`, and `Shutdown` before the process exits.

```go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
defer stop()

tel, err := telemetry.Init(ctx)
if err != nil {
	fmt.Fprintln(os.Stderr, err)
	return
}
// Shutdown ignores the cancellation of ctx, so the last spans are still sent after SIGTERM.
defer func() { _ = tel.Shutdown(ctx) }()

tracer := otel.Tracer("my-service")
```

`Shutdown` flushes the queue. It is bounded to 5 seconds when `ctx` has no deadline, or when its deadline has already
passed, for example after a job timed out.

### Environment

The environment wins over every default.

Values are matched in lowercase. `OTEL_TRACES_EXPORTER` and `OTEL_EXPORTER_OTLP_PROTOCOL` are not read: traces always go out over
OTLP/HTTP with protobuf.

| Variable | Default | Notes |
|---|---|---|
| `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` | | The resource. No process or host detector is used. |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_TIMEOUT`, ... | the SDK defaults | OTLP over HTTP with protobuf. Export retries are off. |
| `OTEL_PROPAGATORS` | `b3multi,tracecontext` | Also `b3` and `none`. `tracecontext` is always applied last, so `tracestate` is kept. An unknown name, such as `baggage`, makes `Init` return an error. B3 headers are sent only for a valid span. |
| `OTEL_TRACES_SAMPLER` | `always_on` | |
| `OTEL_SDK_DISABLED` | `false` | With `true` no span is made, but the propagator is still set. |

## Record an error

`End` ends the span. When `*err` is not nil, it first records the error with its stack trace and sets the status to
ERROR. The stack is the one the error carries in `%+v`, or else the stack of the `End` call.

```go
load := func(ctx context.Context) (err error) {
	_, span := tracer.Start(ctx, "load")
	defer telemetry.End(span, &err)

	return errors.New("boom")
}
```

## Trace ids in logs

```go
traceID, spanID := telemetry.TraceIDs(ctx)
logger.Info("request done", "trace_id", traceID, "span_id", spanID)
```

Both are empty when `ctx` has no valid span.

## Test

`teltest.NewRecorder` calls `Init` with an in-memory exporter, so a test sees the spans that were ended. It restores
the global provider and propagator when the test ends. Tests that use it must not run in parallel, because `Init` sets
global state.

```go
func TestLoad(t *testing.T) {
	tel, recorder := teltest.NewRecorder(t)

	_, span := tel.TracerProvider().Tracer("my-service").Start(t.Context(), "load")
	err := errors.New("boom")
	telemetry.End(span, &err)

	spans := recorder.ByName("load")
	require.Len(t, spans, 1)
	assert.Equal(t, codes.Error, spans[0].Status().Code)
}
```

## Examples in this file

The code above is copied from `example_test.go` and `teltest/example_test.go`, which CI compiles, except the
`logger.Info` line, which depends on your logger. `ExampleEnd` and `ExampleTraceIDs` also run and check their output;
`ExampleInit` is only compiled, because it would connect to a collector. `TestLoad` in `teltest/example_test.go` runs.
