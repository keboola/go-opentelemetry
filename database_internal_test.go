package telemetry

import (
	"strings"
	"testing"
)

// About 8 KB, as a long stack trace.
var longStack = strings.Repeat("github.com/keboola/example/internal/service.(*Service).Do\n\t/app/service.go:42\n", 100)

func BenchmarkMaskBadValues(b *testing.B) {
	for name, text := range map[string]string{
		"long stack without a database error": longStack,
		"long stack with a bad value":         `ERROR: bad: "made-up" (SQLSTATE 22P02)` + "\n" + longStack,
		"bad value":                           `ERROR: invalid input syntax for type integer: "made-up" (SQLSTATE 22P02)`,
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				maskBadValues(text)
			}
		})
	}
}

func BenchmarkMaskSQL(b *testing.B) {
	statement := strings.Repeat(`SELECT "name" FROM jobs WHERE status = 'created' AND id = $1 LIMIT 10; `, 6)

	b.ReportAllocs()
	for b.Loop() {
		maskSQL(statement, true)
	}
}
