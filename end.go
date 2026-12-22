package telemetry

import (
	"errors"
	"fmt"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const exceptionStacktraceKey = attribute.Key("exception.stacktrace")

// End ends the span. When *err is not nil, it first records the error with its stack trace and sets the status
// to ERROR. The stack is the one the error carries in `%+v`, or else the stack of the End call. When the function
// panics, the span gets the error `panic: ...` with the stack, and the panic goes on.
//
//	defer telemetry.End(span, &err)
func End(span trace.Span, err *error) {
	// recover works here only because End itself is the deferred function.
	if recovered := recover(); recovered != nil {
		endPanicked(span, recovered)
		panic(recovered)
	}
	defer span.End()

	if err == nil || *err == nil {
		return
	}

	opts := []trace.EventOption{trace.WithStackTrace(true)}
	if stack := fmt.Sprintf("%+v", *err); stack != (*err).Error() {
		opts = []trace.EventOption{trace.WithAttributes(exceptionStacktraceKey.String(stack))}
	}
	span.RecordError(*err, opts...)
	span.SetStatus(codes.Error, (*err).Error())
}

func endPanicked(span trace.Span, recovered any) {
	// A handler panics with ErrAbortHandler to stop a response, so it is no error.
	if recovered != http.ErrAbortHandler { //nolint:errorlint // the handler aborts with this exact value
		span.RecordError(errors.New("panic: "+fmt.Sprint(recovered)), trace.WithStackTrace(true))
		span.SetStatus(codes.Error, "panic")
	}
	span.End()
}
