package telemetry

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

// The cases of a PostgreSQL statement, and of any other system, which the library does not tell apart.
var sqlCases = []struct {
	name     string
	postgres bool
	sql      string
	want     string
}{
	{
		"texts and numbers", true, `SELECT a FROM t WHERE s = 'created' AND id = $1 LIMIT 10`,
		`SELECT a FROM t WHERE s = ? AND id = $1 LIMIT ?`,
	},
	{"doubled quotes", true, `SELECT 'a''made-up' FROM t`, `SELECT ? FROM t`},
	{
		"quoted names", true, `SELECT "UserName", "it's" FROM "Users" WHERE p = 'made-up'`,
		`SELECT "UserName", "it's" FROM "Users" WHERE p = ?`,
	},
	{
		"a backslash is not an escape", true, `SELECT * FROM t WHERE path = 'C:\' AND p = 'made-up'`,
		`SELECT * FROM t WHERE path = ? AND p = ?`,
	},
	{"escape string", true, `SELECT E'a\'made-up', 'b'`, `SELECT ?, ?`},
	{
		"prefixed strings", true, `SELECT X'DEADBEEF', N'made-up', _utf8mb4'made-up', b'101', U&'made-up'`,
		`SELECT ?, ?, ?, ?, ?`,
	},
	{
		"dollar quotes", true, "SELECT $$ it's made-up $$, $tag$ made-up $$ $tag$ FROM t WHERE a = $1",
		`SELECT ?, ? FROM t WHERE a = $1`,
	},
	{"hex and binary", true, `SELECT 0xDEADBEEF, 0b1010`, `SELECT ?, ?`},
	{
		"numbers", true, `SELECT 42, 3.14, 1e10, .5 FROM t WHERE a = -5 AND b=a-1`,
		`SELECT ?, ?, ?, ? FROM t WHERE a = -? AND b=a-?`,
	},
	{"a number before a word", true, `SELECT 1.5x, 1e3x`, `SELECT ?.5x, 1e3x`},
	{"booleans", true, `UPDATE t SET a = TRUE, b = false`, `UPDATE t SET a = ?, b = ?`},
	{
		"words with booleans in them", true, `SELECT is_true, untrue, falsehood, true1, t.TRUE, $false FROM truefalse`,
		`SELECT is_true, untrue, falsehood, true1, t.?, $? FROM truefalse`,
	},
	{
		"words with digits", true, `SELECT t0.id AS id_1, o0_.name, 2fa_code FROM users t0 WHERE t0.id = $2`,
		`SELECT t0.id AS id_1, o0_.name, 2fa_code FROM users t0 WHERE t0.id = $2`,
	},
	{"words with letters beyond ASCII", true, `SELECT č1, año FROM t`, `SELECT č1, año FROM t`},
	{"list of values", true, `SELECT * FROM t WHERE id IN (1, 2, 3)`, `SELECT * FROM t WHERE id IN (?)`},
	{"list of placeholders", true, `DELETE FROM t WHERE id in (?, ?,?)`, `DELETE FROM t WHERE id in (?)`},
	{"line comment", true, "SELECT a -- it's made-up\nFROM t", "SELECT a --?\nFROM t"},
	{"block comment", true, `SELECT /* it's made-up */ a FROM t`, `SELECT /*?*/ a FROM t`},
	{"hash is an operator", true, `SELECT data #> '{a}' FROM t`, `SELECT data #> ? FROM t`},
	{"hash is a comment", false, "SELECT a # it's made-up\nFROM t", "SELECT a #?\nFROM t"},
	{"double quoted text of another system", false, `SELECT "made-up" FROM t`, `SELECT ? FROM t`},
	{"backticks", false, "SELECT `o'k` FROM t WHERE p = 'made-up'", "SELECT `o'k` FROM t WHERE p = ?"},
	{"backslash of another system", false, `SELECT 'a\'made-up'`, `?`},
	{"open string", true, `SELECT * FROM t WHERE p = 'made-up trunc`, `SELECT * FROM t WHERE p = ?`},
	{"open escape string", true, `SELECT E'made-up\`, `SELECT ?`},
	{"open quoted name", true, `SELECT "made-up`, `SELECT ?`},
	{"open backtick", false, "SELECT `made-up", `SELECT ?`},
	{"open dollar quote", true, `SELECT $$ made-up`, `SELECT ?`},
	{"open comment", true, `SELECT a /* made-up`, `SELECT a /*?*/`},
	{"empty", true, ``, ``},
}

func TestMaskSQL(t *testing.T) {
	t.Parallel()

	for _, test := range sqlCases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, test.want, maskSQL(test.sql, test.postgres))
		})
	}
}

// A statement can be cut anywhere, for example by a limit of the SDK.
func TestMaskSQL_ACutStatementKeepsNoValue(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		postgres bool
		sql      string
	}{
		{true, `SELECT 'a''SECRET', E'b\'SECRET', U&'SECRET', $tag$ SECRET $tag$, $$ SECRET $$, "it's", /* SECRET */ 'SECRET'`},
		{false, "SELECT 'a''SECRET', \"SECRET\", $$ SECRET $$, # SECRET\n -- SECRET\n 'SECRET'"},
	} {
		for length := range len(test.sql) + 1 {
			assert.NotContains(t, maskSQL(test.sql[:length], test.postgres), "SEC", test.sql[:length])
		}
	}
}

// A reader that is not linear does not finish these.
func TestMaskSQL_ReadsALongStatementOnce(t *testing.T) {
	t.Parallel()

	for _, part := range []string{`'`, `"`, `$`, `$a`, `/*`, `1.`, `.1a`, `a`, `_`, `true`, `1e`} {
		maskSQL(strings.Repeat(part, 200_000), true)
		maskSQL(strings.Repeat(part, 200_000), false)
	}
}

func FuzzMaskSQL(f *testing.F) {
	for _, test := range sqlCases {
		f.Add(test.sql, test.postgres)
	}

	f.Fuzz(func(t *testing.T, sql string, postgres bool) {
		masked := maskSQL(sql, postgres)

		if utf8.ValidString(sql) {
			assert.True(t, utf8.ValidString(masked), "%q", masked)
		}
		// Whatever follows a text, the text stays hidden.
		if !strings.Contains(sql, "SEC") {
			assert.NotContains(t, maskSQL(`SELECT 'SECRET', `+sql, postgres), "SEC", "%q", sql)
		}
	})
}
