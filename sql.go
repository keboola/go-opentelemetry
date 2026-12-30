package telemetry

import (
	"regexp"
	"strings"
)

// listOfValues is a list after IN, which is shortened so that statements of different lengths look the same.
var listOfValues = regexp.MustCompile(`(?i)\b(IN)\s*\(\s*\?(?:\s*,\s*\?)*\s*\)`)

// maskSQL replaces the texts, numbers, booleans and comments of an SQL statement with `?`. Names and `$1` stay. The
// result matches the SQL rule of keboola/opentelemetry-bundle. A statement of another system than PostgreSQL also
// loses its double quoted texts, and is hidden whole when it has a backslash: there is no telling where its texts end.
func maskSQL(sql string, postgres bool) string {
	if !postgres && strings.Contains(sql, `\`) {
		return "?"
	}

	var masked strings.Builder
	// The statement is read once, from the left: a quote in a text, a comment or a name must not start a text.
	for i := 0; i < len(sql); {
		length, replacement := sqlToken(sql[i:], i > 0 && (isWordByte(sql[i-1]) || sql[i-1] == '$'), postgres)
		if replacement == "" {
			replacement = sql[i : i+length]
		}
		masked.WriteString(replacement)
		i += length
	}

	return listOfValues.ReplaceAllString(masked.String(), "$1 (?)")
}

// sqlToken returns the length of the token that s starts with, and what replaces it. An empty replacement keeps it.
func sqlToken(s string, afterWord, postgres bool) (int, string) {
	switch c := s[0]; {
	case c == '-' && strings.HasPrefix(s, "--"):
		return lineLength(s), "--?"
	case c == '#' && !postgres:
		return lineLength(s), "#?"
	case c == '/' && strings.HasPrefix(s, "/*"):
		return through(s, 2, "*/"), "/*?*/"
	case c == '\'':
		return quotedLength(s, 0, false), "?"
	case c == '"' || c == '`':
		length := quotedLength(s, 0, false)
		// Only PostgreSQL is known to use `"` for names. A name without its end can be anything.
		if (c == '`' || postgres) && strings.Count(s[:length], s[:1])%2 == 0 {
			return length, ""
		}
		return length, "?"
	case c == '$':
		return dollarToken(s, afterWord)
	case isDigit(c) || c == '.' && len(s) > 1 && isDigit(s[1]):
		return numberToken(s, afterWord)
	case isWordByte(c):
		return wordToken(s, afterWord)
	default:
		return 1, ""
	}
}

// dollarToken reads a `$1`, or a text between `$$` or `$tag$`.
func dollarToken(s string, afterWord bool) (int, string) {
	if len(s) > 1 && isDigit(s[1]) {
		return 1 + digits(s[1:]), ""
	}
	tag := 1
	for tag < len(s) && isWordByte(s[tag]) && s[tag] < 0x80 {
		tag++
	}
	if afterWord || tag == len(s) || s[tag] != '$' {
		return 1, ""
	}

	return through(s, tag+1, s[:tag+1]), "?"
}

func wordToken(s string, afterWord bool) (int, string) {
	length := 1
	for length < len(s) && (isWordByte(s[length]) || s[length] == '$') {
		length++
	}
	word, rest := s[:length], s[length:]

	// A text can have a prefix, such as E'..', N'..', _utf8'..' or U&'..'.
	if !afterWord {
		switch {
		case (word == "e" || word == "E") && strings.HasPrefix(rest, "'"):
			return quotedLength(s, length, true), "?"
		case strings.HasPrefix(rest, "'") && (len(word) == 1 && strings.ContainsAny(word, "bBnNxX") ||
			len(word) > 1 && word[0] == '_' && !strings.ContainsAny(word[1:], "_$")):
			return quotedLength(s, length, false), "?"
		case (word == "u" || word == "U") && strings.HasPrefix(rest, "&'"):
			return quotedLength(s, length+1, false), "?"
		}
	}
	if strings.EqualFold(word, "true") || strings.EqualFold(word, "false") {
		return length, "?"
	}

	return length, ""
}

// numberToken reads a number. Digits that go on as a word, such as 2fa, are a name.
func numberToken(s string, afterWord bool) (int, string) {
	if !afterWord && len(s) > 2 && s[0] == '0' {
		switch {
		case (s[1] == 'x' || s[1] == 'X') && isHex(s[2]):
			return 2 + countWhile(s[2:], isHex), "?"
		case (s[1] == 'b' || s[1] == 'B') && (s[2] == '0' || s[2] == '1'):
			return 2 + countWhile(s[2:], func(c byte) bool { return c == '0' || c == '1' }), "?"
		}
	}

	whole := digits(s)
	ends := []int{whole}
	if whole < len(s) && s[whole] == '.' {
		ends = []int{whole + 1 + digits(s[whole+1:]), whole}
	}
	for _, end := range ends {
		if end == 0 {
			continue
		}
		if end+1 < len(s) && (s[end] == 'e' || s[end] == 'E') {
			sign := 0
			if s[end+1] == '+' || s[end+1] == '-' {
				sign = 1
			}
			if exponent := digits(s[end+1+sign:]); exponent > 0 {
				end += 1 + sign + exponent
			}
		}
		if end == len(s) || !isWordByte(s[end]) && s[end] != '$' || isDigit(s[end]) {
			return end, "?"
		}
	}
	if whole == 0 {
		return 1, ""
	}

	length, _ := wordToken(s, true)

	return length, ""
}

// quotedLength returns the length of s through the quote that closes the one at open. A doubled quote does not close,
// nor does one after a backslash when escapes is true. Without a closing quote the text goes to the end.
func quotedLength(s string, open int, escapes bool) int {
	quote := s[open]
	for i := open + 1; i < len(s); i++ {
		switch {
		case escapes && s[i] == '\\':
			i++
		case s[i] != quote:
		case i+1 < len(s) && s[i+1] == quote:
			i++
		default:
			return i + 1
		}
	}

	return len(s)
}

// through returns the length of s through the first closer at or after from, or of the whole s without one.
func through(s string, from int, closer string) int {
	if i := strings.Index(s[from:], closer); i >= 0 {
		return from + i + len(closer)
	}

	return len(s)
}

func lineLength(s string) int {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return i
	}

	return len(s)
}

func countWhile(s string, is func(byte) bool) int {
	n := 0
	for n < len(s) && is(s[n]) {
		n++
	}

	return n
}

func digits(s string) int {
	return countWhile(s, isDigit)
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// isWordByte tells whether c can be a part of a name. A byte of a character beyond ASCII can.
func isWordByte(c byte) bool {
	return c == '_' || isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
