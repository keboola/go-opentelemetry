package telemetry

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedactInText(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, text, want string }{
		{"no URL", "connection refused", "connection refused"},
		{
			"path, query and user info go",
			`Get "https://user:pw@example.com:8443/a/b?token=abc#x": dial tcp`,
			`Get "https://example.com:8443": dial tcp`,
		},
		{"the closing dot stays", "failed https://a.example.com/x.", "failed https://a.example.com."},
		{"JSON escaped", `{"url":"https:\/\/example.com\/a?x=1"}`, `{"url":"https:\/\/example.com"}`},
		{"IPv6 with a port", "http://[::1]:8080/path", "http://[::1]:8080"},
		{"every URL of a text", "a http://one.test/x b https://two.test:81/y?z", "a http://one.test b https://two.test:81"},
		{"no host but a user name and a password", "http://user:pass", "http://" + redactedValue},
		{
			"a quoted URL with a raw space in the query",
			`Get "http://h.example.com/p?q=a b&token=secret": dial tcp`,
			`Get "http://h.example.com": dial tcp`,
		},
		{
			"a quoted URL with an escaped quote in the query",
			`Get "http://h.example.com/p?q=a\"b c&token=secret": dial tcp`,
			`Get "http://h.example.com": dial tcp`,
		},
		{
			"a quoted URL in JSON with a raw space in the query",
			`{"msg":"Get \"http://h.example.com/p?q=a b&token=secret\": dial tcp"}`,
			`{"msg":"Get \"http://h.example.com\": dial tcp"}`,
		},
		{"a quoted URL without a host", `Get "http://user:pass b": x`, `Get "http://` + redactedValue + `": x`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, redactInText(tt.text))
		})
	}
}

func TestOriginOf(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, url, want string }{
		{"full URL", "https://user:pw@example.com:8443/p?q=1#f", "https://example.com:8443"},
		{"IPv6", "https://[::1]:80/x", "https://[::1]:80"},
		{"not absolute", "/relative/path?token=abc", redactedValue},
		{"empty", "", redactedValue},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, originOf(tt.url))
		})
	}
}

func TestRedactionEnabled(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]bool{
		"": true, "on": true, "url": true, "ON": true, " url ": true, "sql,url": true,
		"unknown": true, "sql": true,
		"off": false, "false": false, "0": false, "no": false, " Off ": false,
	} {
		assert.Equal(t, want, redactionEnabled(value), "KBC_OTEL_REDACTION=%q", value)
	}
}
