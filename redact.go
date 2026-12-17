package telemetry

import (
	"regexp"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const redactedValue = "[redacted]"

var (
	urlInText = regexp.MustCompile(`(:\\?/\\?/)([^\s<>"` + "`" + `]*)`)
	// A URL inside quotes ends at the closing quote. Go prints the URL of a failed request this way, and a raw space
	// in its query must not end it. The first form is the quoted text inside JSON, the second is the plain text.
	quotedURL = regexp.MustCompile(
		`(?s)\\"([A-Za-z][A-Za-z0-9+.-]*:\\?/\\?/)(.*?)\\"|"([A-Za-z][A-Za-z0-9+.-]*:\\?/\\?/)((?:[^"\\]|\\.)*)"`,
	)
	absoluteURL  = regexp.MustCompile(`(?s)^([A-Za-z][A-Za-z0-9+.-]*://)(.*)$`)
	hostAndPort  = regexp.MustCompile(`^(?:\[[0-9A-Fa-f:.%]+\]|[A-Za-z0-9._%\x{80}-\x{10FFFF}-]*)(?::[0-9]+)?`)
	closingMarks = regexp.MustCompile(`['")\]},.;:!\\]*$`)
)

const closingMarkChars = `'")]},.;:!`

// redactionEnabled tells whether the url area is on. Only the values of KBC_OTEL_REDACTION that switch redaction off
// turn it off, so that a typo never exports URLs.
func redactionEnabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "false", "0", "no":
		return false
	default:
		return true
	}
}

// redactSpan returns a copy of the span without the URL parts that can hold secrets. On a CLIENT span the URL
// attributes keep scheme, host and port. In the status and in the events of any span, a URL keeps scheme, host and port.
func redactSpan(span sdktrace.ReadOnlySpan) sdktrace.ReadOnlySpan {
	attributes := span.Attributes()
	if span.SpanKind() == trace.SpanKindClient {
		attributes = redactClientAttributes(attributes)
	}

	status := span.Status()
	status.Description = redactInText(status.Description)

	events := make([]sdktrace.Event, len(span.Events()))
	for i, event := range span.Events() {
		event.Name = redactInText(event.Name)
		event.Attributes = redactTextAttributes(event.Attributes)
		events[i] = event
	}

	return redactedSpan{
		ReadOnlySpan: span,
		name:         redactInText(span.Name()),
		attributes:   attributes,
		status:       status,
		events:       events,
	}
}

type redactedSpan struct {
	sdktrace.ReadOnlySpan
	name       string
	attributes []attribute.KeyValue
	status     sdktrace.Status
	events     []sdktrace.Event
}

func (s redactedSpan) Name() string                     { return s.name }
func (s redactedSpan) Attributes() []attribute.KeyValue { return s.attributes }
func (s redactedSpan) Status() sdktrace.Status          { return s.status }
func (s redactedSpan) Events() []sdktrace.Event         { return s.events }

func redactClientAttributes(attributes []attribute.KeyValue) []attribute.KeyValue {
	redacted := make([]attribute.KeyValue, 0, len(attributes))
	for _, kv := range attributes {
		switch kv.Key {
		case "url.full", "http.url", "url.original":
			kv.Value = attribute.StringValue(originOf(kv.Value.AsString()))
		case "url.path", "url.query", "url.fragment", "http.target":
			continue
		}
		redacted = append(redacted, kv)
	}

	return redacted
}

func redactTextAttributes(attributes []attribute.KeyValue) []attribute.KeyValue {
	redacted := make([]attribute.KeyValue, len(attributes))
	for i, kv := range attributes {
		if kv.Value.Type() == attribute.STRING {
			kv.Value = attribute.StringValue(redactInText(kv.Value.AsString()))
		}
		redacted[i] = kv
	}

	return redacted
}

// redactInText reduces every URL in a text to its scheme, host and port.
func redactInText(text string) string {
	if !strings.Contains(text, ":/") && !strings.Contains(text, `:\/`) {
		return text
	}

	text = quotedURL.ReplaceAllStringFunc(text, func(match string) string {
		groups := quotedURL.FindStringSubmatch(match)
		if groups[1] != "" {
			return `\"` + groups[1] + hostOrRedacted(groups[2]) + `\"`
		}

		return `"` + groups[3] + hostOrRedacted(groups[4]) + `"`
	})

	return urlInText.ReplaceAllStringFunc(text, func(match string) string {
		groups := urlInText.FindStringSubmatch(match)
		return groups[1] + reduceToHost(strings.ReplaceAll(groups[2], `\/`, "/"))
	})
}

func hostOrRedacted(afterScheme string) string {
	host, _, ok := splitHost(strings.ReplaceAll(afterScheme, `\/`, "/"))
	if !ok {
		return redactedValue
	}

	return host
}

// originOf reduces an absolute URL to its scheme, host and port. Anything else is replaced.
func originOf(url string) string {
	groups := absoluteURL.FindStringSubmatch(url)
	if groups == nil {
		return redactedValue
	}
	host, _, ok := splitHost(groups[2])
	if !ok {
		return redactedValue
	}

	return groups[1] + host
}

// reduceToHost keeps the host and port of what follows `://`, and the punctuation that closes the sentence.
func reduceToHost(afterScheme string) string {
	host, rest, ok := splitHost(afterScheme)
	if !ok {
		return redactedValue
	}

	return host + closingMarks.FindString(rest)
}

// splitHost returns the host with its port, and what follows it. It is not ok when the authority is not a host, for
// example a user name and a password without a host.
func splitHost(afterScheme string) (host, rest string, ok bool) {
	authorityLength := strings.IndexAny(afterScheme, "/?#\\ \t\r\n")
	if authorityLength < 0 {
		authorityLength = len(afterScheme)
	}
	authority := afterScheme[:authorityLength]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}

	host = hostAndPort.FindString(authority)
	afterHost := authority[len(host):]
	if strings.Trim(afterHost, closingMarkChars) != "" {
		return "", "", false
	}

	return host, afterHost + afterScheme[authorityLength:], true
}
