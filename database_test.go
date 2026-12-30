package telemetry_test

import (
	"context"
	"strings"
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// failed returns the exported span of an operation that failed with the text, and the texts that the library looks at.
func failed(t *testing.T, kind trace.SpanKind, text string) (status, message, stacktrace string) {
	t.Helper()

	span := ended(t, kind, func(span trace.Span) {
		span.SetStatus(codes.Error, text)
		span.AddEvent("exception", trace.WithAttributes(
			attribute.String("exception.message", text),
			attribute.String("exception.stacktrace", text+"\ngoroutine 1 [running]:\nmain.main()"),
		))
	})
	require.Len(t, span.Events(), 1)
	for _, kv := range span.Events()[0].Attributes {
		switch kv.Key {
		case "exception.message":
			message = kv.Value.AsString()
		case "exception.stacktrace":
			stacktrace = kv.Value.AsString()
		}
	}

	return span.Status().Description, message, stacktrace
}

// A PostgreSQL error of SQLSTATE class 22 quotes the value that it refused.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_HidesTheValueOfAPostgresError(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "")

	for name, test := range map[string]struct{ text, want string }{
		"wrong integer": {
			`ERROR: invalid input syntax for type integer: "made-up" (SQLSTATE 22P02)`,
			`ERROR: invalid input syntax for type integer: "?" (SQLSTATE 22P02)`,
		},
		"out of range": {
			`ERROR: value "99999999999" is out of range for type integer (SQLSTATE 22003)`,
			`ERROR: value "?" is out of range for type integer (SQLSTATE 22003)`,
		},
		"a quote inside the value": {
			`ERROR: invalid input syntax for type uuid: "made"up" (SQLSTATE 22P02)`,
			`ERROR: invalid input syntax for type uuid: "?" (SQLSTATE 22P02)`,
		},
		"a new line inside the value": {
			"ERROR: invalid input syntax for type integer: \"made\nup\" (SQLSTATE 22P02)",
			`ERROR: invalid input syntax for type integer: "?" (SQLSTATE 22P02)`,
		},
		"a value that looks like an error": {
			`ERROR: invalid input syntax for type integer: "ERROR: made (SQLSTATE 22P02) up" (SQLSTATE 22P02)`,
			`ERROR: invalid input syntax for type integer: "?" (SQLSTATE 22P02)`,
		},
		"a quote without its end": {
			`ERROR: invalid input syntax for type integer: "made up (SQLSTATE 22P02)`,
			`ERROR: invalid input syntax for type integer: "?" (SQLSTATE 22P02)`,
		},
		"a quoted text before the error stays": {
			`get "items": ERROR: invalid input syntax for type integer: "made-up" (SQLSTATE 22P02): retry`,
			`get "items": ERROR: invalid input syntax for type integer: "?" (SQLSTATE 22P02): retry`,
		},
		"two errors": {
			`ERROR: bad: "made" (SQLSTATE 22P02)` + "\n" + `ERROR: bad: "up" (SQLSTATE 22007)`,
			`ERROR: bad: "?" (SQLSTATE 22007)`,
		},
		"another severity": {
			`FATAL: invalid value for parameter "TimeZone": "made/up" (SQLSTATE 22023)`,
			`FATAL: invalid value for parameter "?" (SQLSTATE 22023)`,
		},
		"inside JSON": {
			`{"error":"ERROR: invalid input syntax for type integer: \"made-up\" (SQLSTATE 22P02)"}`,
			`{"error":"ERROR: invalid input syntax for type integer: \"?" (SQLSTATE 22P02)"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			status, message, stacktrace := failed(t, trace.SpanKindInternal, test.text)

			assert.Equal(t, test.want, status, "status")
			assert.Equal(t, test.want, message, "exception.message")
			assert.Equal(t, test.want+"\ngoroutine 1 [running]:\nmain.main()", stacktrace, "exception.stacktrace")
		})
	}
}

// Only the values of class 22 go. Names, and the errors of other databases, stay.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_KeepsOtherDatabaseErrors(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "")

	for name, text := range map[string]string{
		"duplicate key":   `ERROR: duplicate key value violates unique constraint "t_email_key" (SQLSTATE 23505)`,
		"missing table":   `ERROR: relation "orders" does not exist (SQLSTATE 42P01)`,
		"no quotes":       `ERROR: division by zero (SQLSTATE 22012)`,
		"deadlock":        `ERROR: deadlock detected (SQLSTATE 40P01)`,
		"Snowflake value": `100038 (22018): 01b2: Numeric value 'made-up' is not recognized`,
		"Snowflake name":  `002003 (42S02): SQL compilation error: Object '"DB"."S"."ORDERS"' does not exist`,
		"BigQuery value":  `googleapi: Error 400: Could not cast literal "made-up" to type DATE at [1:8], invalidQuery`,
		"BigQuery bare":   `Bad int64 value: made-up`,
		"context":         `context canceled`,
	} {
		t.Run(name, func(t *testing.T) {
			status, message, _ := failed(t, trace.SpanKindClient, text)

			assert.Equal(t, text, status)
			assert.Equal(t, text, message)
		})
	}
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_HidesTheValuesOfAStatement(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "sql")

	const statement = `SELECT "Name" FROM t WHERE a = 'made-up' AND id = $1 LIMIT 10`
	span := ended(t, trace.SpanKindClient, func(span trace.Span) {
		span.SetName("query " + statement)
		span.SetAttributes(
			attribute.String("db.system.name", "postgresql"),
			attribute.String("db.query.text", statement),
			attribute.String("db.statement", statement),
		)
		// ended looks the span up by its name.
		span.SetName("operation")
	})

	const want = `SELECT "Name" FROM t WHERE a = ? AND id = $1 LIMIT ?`
	for _, key := range []string{"db.query.text", "db.statement"} {
		value, ok := attrValue(span, key)
		require.True(t, ok, key)
		assert.Equal(t, want, value.AsString(), key)
	}
}

// A double quoted text is a name only in PostgreSQL.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_HidesDoubleQuotedTextsOfAnotherDatabase(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "")

	for name, system := range map[string][]attribute.KeyValue{
		"another system": {attribute.String("db.system.name", "mysql")},
		"no system":      nil,
	} {
		t.Run(name, func(t *testing.T) {
			span := ended(t, trace.SpanKindClient, func(span trace.Span) {
				span.SetAttributes(append(system, attribute.String("db.query.text", `SELECT "made-up"`))...)
			})

			value, ok := attrValue(span, "db.query.text")
			require.True(t, ok)
			assert.Equal(t, "SELECT ?", value.AsString())
		})
	}
}

// otelpgx puts the whole statement into the span name unless it is told to trim it.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_HidesTheValuesInASpanName(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "")

	for _, prefix := range []string{"query ", "batch query ", "prepare "} {
		tel, exporter := initRecording(t)
		ctx, parent := tel.TracerProvider().Tracer("test").Start(t.Context(), "parent")
		_, span := tel.TracerProvider().Tracer("test").Start(ctx, prefix+"SELECT 'made-up'",
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(attribute.String("db.system.name", "postgresql")))
		span.End()
		parent.End()

		names := make([]string, 0, 2)
		for _, exported := range exporter.GetSpans() {
			names = append(names, exported.Name)
		}
		assert.Equal(t, []string{prefix + "SELECT ?", "parent"}, names)
	}
}

// keeper holds the spans as the SDK made them.
type keeper struct{ spans []sdktrace.ReadOnlySpan }

func (*keeper) OnStart(context.Context, sdktrace.ReadWriteSpan) {}
func (k *keeper) OnEnd(span sdktrace.ReadOnlySpan)              { k.spans = append(k.spans, span) }
func (*keeper) Shutdown(context.Context) error                  { return nil }
func (*keeper) ForceFlush(context.Context) error                { return nil }

// Only the exported copy changes.
//
//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_LeavesTheSpanOfTheServiceAsItIs(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "")

	const text = `ERROR: bad: "made-up" (SQLSTATE 22P02)`
	kept := &keeper{}
	tel, err := telemetry.Init(t.Context(), telemetry.WithExporter(tracetest.NewInMemoryExporter()),
		telemetry.WithSpanProcessor(kept))
	require.NoError(t, err)

	_, span := tel.TracerProvider().Tracer("test").Start(t.Context(), "operation")
	span.SetAttributes(attribute.String("db.query.text", "SELECT 'made-up'"))
	span.SetStatus(codes.Error, text)
	span.AddEvent("exception", trace.WithAttributes(attribute.String("exception.message", text)))
	span.End()

	require.Len(t, kept.spans, 1)
	assert.Equal(t, text, kept.spans[0].Status().Description)
	assert.Equal(t, text, kept.spans[0].Events()[0].Attributes[0].Value.AsString())
	assert.Equal(t, "SELECT 'made-up'", kept.spans[0].Attributes()[0].Value.AsString())
}

//nolint:paralleltest // Init sets the global tracer provider and propagator.
func TestRedaction_OffKeepsDatabaseValues(t *testing.T) {
	t.Setenv("KBC_OTEL_REDACTION", "off")

	const text = `ERROR: bad: "made-up" (SQLSTATE 22P02)`
	status, message, stacktrace := failed(t, trace.SpanKindClient, text)

	assert.Equal(t, text, status)
	assert.Equal(t, text, message)
	assert.True(t, strings.HasPrefix(stacktrace, text), stacktrace)

	span := ended(t, trace.SpanKindClient, func(span trace.Span) {
		span.SetAttributes(attribute.String("db.query.text", "SELECT 'made-up'"))
	})
	value, ok := attrValue(span, "db.query.text")
	require.True(t, ok)
	assert.Equal(t, "SELECT 'made-up'", value.AsString())
}
