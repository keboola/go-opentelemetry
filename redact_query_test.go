package telemetry_test

import (
	"testing"

	telemetry "github.com/keboola/go-opentelemetry"
	"github.com/stretchr/testify/assert"
)

func TestRedactURL_UserInfoOfAURLInsideTheURL(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, url, want string }{
		{"in the path", "https://h.test/f/https://user:pw@in.test/a", "https://h.test/f/https://in.test/a"},
		{"in a key without a value", "https://h.test/p?https://user:pw@in.test/a", "https://h.test/p?https://in.test/a"},
		{"in the fragment", "https://h.test/p#https://user:pw@in.test/a", "https://h.test/p#https://in.test/a"},
		{"both", "https://a:b@h.test/f/https://c:d@in.test", "https://h.test/f/https://in.test"},
		{"an ampersand in the first password", "https://a:b&c@h.test/p", "https://h.test/p"},
		{"an at sign in the path", "https://h.test/users/a@b.cz", "https://h.test/users/a@b.cz"},
		{"an at sign in the query", "https://h.test/p?email=a@b.cz", "https://h.test/p?email=a@b.cz"},
		{"an at sign in a query without a path", "https://h.test?email=a@b.cz", "https://h.test?email=a@b.cz"},
		{
			"a pair after a URL is no user info",
			"/p?next=https://a.test&password=pa@ss",
			"/p?next=https://a.test&password=[redacted]",
		},
		{"an at sign in a pair after a URL", "/p?next=https://a.test&email=a@b.cz", "/p?next=https://a.test&email=a@b.cz"},
		{"a secret key after ://", "?://key=a@b", "?://key=[redacted]"},
		{
			"a secret key that is itself a URL",
			"https://h.test/p?https://password=pa@ss",
			"https://h.test/p?https://password=[redacted]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, telemetry.RedactURL(tc.url))
		})
	}
}

func TestRedactQuery(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, query, want string }{
		{"empty", "", ""},
		{"no secret key", "page=2&q=x", "page=2&q=x"},
		{"secret keys", "code=SECRET1&page=2&api_key=K&Authorization=B", "code=[redacted]&page=2&api_key=[redacted]&Authorization=[redacted]"},
		{"key in brackets", "filter[code]=SECRET1&q=x", "filter[code]=[redacted]&q=x"},
		{"encoded key", "pass%77ord=SECRET1", "pass%77ord=[redacted]"},
		{"a secret key after ://", "://key=a@b", "://key=[redacted]"},
		{"a secret key that is itself a URL", "https://password=pa@ss", "https://password=[redacted]"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, telemetry.RedactQuery(tc.query))
		})
	}
}
