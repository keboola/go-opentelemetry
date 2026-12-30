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

// The time of a long statement grows with its length, not faster.
func BenchmarkMaskSQL(b *testing.B) {
	const statement = `SELECT "name" FROM jobs WHERE status = 'created' AND id = $1 LIMIT 10; `

	for name, repeats := range map[string]int{"400 B": 6, "32 KB": 450, "1 MB": 14_500} {
		b.Run(name, func(b *testing.B) {
			sql := strings.Repeat(statement, repeats)
			b.SetBytes(int64(len(sql)))
			b.ReportAllocs()
			for b.Loop() {
				maskSQL(sql, true)
			}
		})
	}
}
