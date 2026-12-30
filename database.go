package telemetry

import (
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// maskDatabaseValues returns a copy of the span without the values in its PostgreSQL error texts and SQL statements.
func maskDatabaseValues(span sdktrace.ReadOnlySpan) sdktrace.ReadOnlySpan {
	system := ""
	for _, kv := range span.Attributes() {
		if kv.Key == "db.system.name" || kv.Key == "db.system" {
			system = kv.Value.AsString()
		}
	}
	postgres := system == "postgresql"

	name := span.Name()
	if system != "" {
		name = maskSQL(name, postgres)
	}

	attributes := slices.Clone(span.Attributes())
	for i, kv := range attributes {
		if (kv.Key == "db.query.text" || kv.Key == "db.statement") && kv.Value.Type() == attribute.STRING {
			attributes[i] = kv.Key.String(maskSQL(kv.Value.AsString(), postgres))
		}
	}

	status := span.Status()
	status.Description = maskBadValues(status.Description)

	events := slices.Clone(span.Events())
	for i := range events {
		events[i].Attributes = slices.Clone(events[i].Attributes)
		for j, kv := range events[i].Attributes {
			if (kv.Key == "exception.message" || kv.Key == exceptionStacktraceKey) && kv.Value.Type() == attribute.STRING {
				events[i].Attributes[j] = kv.Key.String(maskBadValues(kv.Value.AsString()))
			}
		}
	}

	return redactedSpan{
		ReadOnlySpan: span,
		name:         name,
		attributes:   attributes,
		status:       status,
		events:       events,
		links:        span.Links(),
	}
}

// maskBadValues hides what a PostgreSQL error of SQLSTATE class 22, a bad value, quotes. It takes everything from the
// first quote of the error to the last one before the last such code, because a value can hold quotes and codes itself.
func maskBadValues(text string) string {
	const badValue = "(SQLSTATE 22"
	// Every error text of every span gets here, and Index is much faster than LastIndex on a text without the code.
	if !strings.Contains(text, badValue) {
		return text
	}
	end := strings.LastIndex(text, badValue)

	head := text[:end]
	first := max(strings.Index(head, "ERROR: "), 0)
	quote := strings.IndexByte(head[first:], '"')
	if quote < 0 {
		return text
	}
	first += quote

	after := " "
	if last := strings.LastIndexByte(head, '"'); last > first {
		after = head[last+1:]
	}

	return head[:first] + `"?"` + after + text[end:]
}
