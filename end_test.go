package telemetry_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

type stackError struct{ msg string }

func (e stackError) Error() string { return e.msg }

func (e stackError) Format(s fmt.State, verb rune) {
	_, _ = io.WriteString(s, e.msg)
	if verb == 'v' && s.Flag('+') {
		_, _ = io.WriteString(s, "\nown.Function\n\town/file.go:42")
	}
}

func startSpan(t *testing.T) (func() sdktrace.ReadOnlySpan, func(err *error)) {
	t.Helper()

	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })

	_, span := provider.Tracer("test").Start(t.Context(), "operation")
	read := func() sdktrace.ReadOnlySpan {
		stubs := exporter.GetSpans().Snapshots()
		require.Len(t, stubs, 1)
		return stubs[0]
	}
	end := func(err *error) { telemetry.End(span, err) }

	return read, end
}

func eventAttr(t *testing.T, span sdktrace.ReadOnlySpan, key string) string {
	t.Helper()

	require.Len(t, span.Events(), 1)
	require.Equal(t, "exception", span.Events()[0].Name)
	for _, kv := range span.Events()[0].Attributes {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	return ""
}

func TestEnd_PanicSetsErrorAndPanicsAgain(t *testing.T) {
	t.Parallel()

	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })
	boom := errors.New("boom")
	run := func() (err error) {
		_, span := provider.Tracer("test").Start(t.Context(), "operation")
		defer telemetry.End(span, &err)

		panic(boom)
	}

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = run()
	}()

	assert.Same(t, boom, recovered)
	require.Len(t, exporter.GetSpans(), 1)
	span := exporter.GetSpans()[0]
	assert.Equal(t, codes.Error, span.Status.Code)
	assert.Equal(t, "panic", span.Status.Description)
	require.Len(t, span.Events, 1)
	assert.Equal(t, "exception", span.Events[0].Name)
}

func TestEnd_AbortedResponseIsNoError(t *testing.T) {
	t.Parallel()

	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })
	run := func() (err error) {
		_, span := provider.Tracer("test").Start(t.Context(), "operation")
		defer telemetry.End(span, &err)

		panic(http.ErrAbortHandler)
	}

	assert.PanicsWithValue(t, http.ErrAbortHandler, func() { _ = run() })

	require.Len(t, exporter.GetSpans(), 1)
	span := exporter.GetSpans()[0]
	assert.Equal(t, codes.Unset, span.Status.Code)
	assert.Empty(t, span.Events)
}

func TestEnd_NoError(t *testing.T) {
	t.Parallel()

	read, end := startSpan(t)

	var err error
	end(&err)

	span := read()
	assert.Equal(t, codes.Unset, span.Status().Code)
	assert.Empty(t, span.Events())
}

func TestEnd_NilPointer(t *testing.T) {
	t.Parallel()

	read, end := startSpan(t)

	end(nil)

	assert.Equal(t, codes.Unset, read().Status().Code)
}

func TestEnd_PlainError_RecordsStackOfCaller(t *testing.T) {
	t.Parallel()

	read, end := startSpan(t)

	err := errors.New("boom")
	end(&err)

	span := read()
	assert.Equal(t, codes.Error, span.Status().Code)
	assert.Equal(t, "boom", span.Status().Description)
	assert.Equal(t, "boom", eventAttr(t, span, "exception.message"))
	assert.Contains(t, eventAttr(t, span, "exception.stacktrace"), "TestEnd_PlainError_RecordsStackOfCaller")
}

func TestEnd_ErrorWithOwnStack_RecordsThatStack(t *testing.T) {
	t.Parallel()

	read, end := startSpan(t)

	err := error(stackError{msg: "boom"})
	end(&err)

	span := read()
	assert.Equal(t, codes.Error, span.Status().Code)
	stack := eventAttr(t, span, "exception.stacktrace")
	assert.Contains(t, stack, "own/file.go:42")
	assert.NotContains(t, stack, "TestEnd_ErrorWithOwnStack")
}
