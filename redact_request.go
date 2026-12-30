package telemetry

import (
	"regexp"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

var (
	userInfo = regexp.MustCompile(`^((?:[A-Za-z][A-Za-z0-9+.-]*:)?//)[^/?#]*@`)
	// It stops at `&`: after a URL without a path, `&email=a@b.cz` is a query pair, not user info.
	innerUserInfo = regexp.MustCompile(`(://)[^/?#&]*@`)
	queryPair     = regexp.MustCompile(`([?&#])([^=&#]*)=([^&#]*)`)
	bracket       = regexp.MustCompile(`[\[\]?;]+`)
	schemeStart   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)
	keySeparators = strings.NewReplacer("-", "", "_", "", ".", "", " ", "", "+", "") //nolint:gochecknoglobals // immutable
)

// hasRequestURL tells whether the URL attributes of a span of this kind are the URL of a request.
func hasRequestURL(kind trace.SpanKind) bool {
	return kind == trace.SpanKindClient || kind == trace.SpanKindServer || kind == trace.SpanKindInternal ||
		kind == trace.SpanKindProducer || kind == trace.SpanKindConsumer
}

// redactURLAttributes keeps the path of the URL, and removes user info, the values of secret query keys and the
// fragment attribute. A URL in any other string value is a text.
func redactURLAttributes(attributes []attribute.KeyValue) []attribute.KeyValue {
	redacted := make([]attribute.KeyValue, 0, len(attributes))
	for _, kv := range attributes {
		switch kv.Key {
		case "url.fragment":
			continue
		case "url.query":
			kv.Value = attribute.StringValue(redactQuery(kv.Value.AsString()))
		case "http.target", "url.full", "http.url", "url.original":
			kv.Value = attribute.StringValue(redactRequestURL(kv.Value.AsString()))
		default:
			kv = redactTextValue(kv)
		}
		redacted = append(redacted, kv)
	}

	return redacted
}

// redactTextValue treats the string values of an attribute as texts, also the ones in its lists and maps.
func redactTextValue(kv attribute.KeyValue) attribute.KeyValue {
	switch kv.Value.Type() {
	case attribute.STRING:
		kv.Value = attribute.StringValue(redactInText(kv.Value.AsString()))
	case attribute.STRINGSLICE:
		values := kv.Value.AsStringSlice()
		for i, value := range values {
			values[i] = redactInText(value)
		}
		kv.Value = attribute.StringSliceValue(values)
	case attribute.SLICE:
		values := kv.Value.AsSlice()
		for i, value := range values {
			values[i] = redactTextValue(attribute.KeyValue{Value: value}).Value
		}
		kv.Value = attribute.SliceValue(values...)
	case attribute.MAP:
		kv.Value = attribute.MapValue(redactTextAttributes(kv.Value.AsMap())...)
	default:
	}

	return kv
}

// RedactURL is the rule for the URL attributes of a span, as a function of a string, for example for an access log
// line. It keeps the path, and removes the user info and the value of every secret query key.
func RedactURL(url string) string {
	return redactRequestURL(url)
}

// RedactQuery is the same rule for a query string without the `?`, for example to write a masked `url.query` yourself.
func RedactQuery(query string) string {
	return redactQuery(query)
}

// maxNestedURLDepth is how many levels of relative URLs inside values are looked into. Every level costs one more pass
// over the URL, and without a limit the cost of a long URL grows with the square of its length or more.
const maxNestedURLDepth = 3

// redactRequestURL removes the user info of a URL, and the value of every secret query key. A URL in a value stays as
// scheme, host and port, and a relative URL in a value loses the values of its own secret query keys, down to
// maxNestedURLDepth levels. A value is decoded once, so a relative URL that is encoded twice is not looked into.
func redactRequestURL(url string) string {
	url = userInfo.ReplaceAllString(url, "$1")
	if start := strings.IndexAny(url, "?#"); start >= 0 {
		url = url[:start] + redactPairs(url[start:], maxNestedURLDepth)
	}

	// After the pairs: before them it can take the name of a secret key with it, as in `?https://password=pa@ss`.
	return innerUserInfo.ReplaceAllString(url, "$1")
}

// redactPairs masks the values of the secret keys in the query pairs of text, and looks into the other values for
// depth more levels.
func redactPairs(text string, depth int) string {
	return queryPair.ReplaceAllStringFunc(text, func(match string) string {
		groups := queryPair.FindStringSubmatch(match)
		key, value := groups[2], groups[3]
		if isSecretKey(key) || hasSchemelessUserInfo(value) {
			value = redactedValue
		} else {
			value = redactAfterSemicolon(redactValue(value, depth))
		}

		return groups[1] + key + "=" + value
	})
}

// hasSchemelessUserInfo tells whether a query value is a URL such as //user:pw@host. Its user info can be encoded in
// several ways, so such a value is hidden as a whole.
func hasSchemelessUserInfo(value string) bool {
	return slices.ContainsFunc([]string{value, rawURLDecode(value)}, func(url string) bool {
		return strings.HasPrefix(url, "//") && userInfo.MatchString(url)
	})
}

// redactAfterSemicolon masks a secret pair inside a value, because some servers also separate pairs with `;`. The
// secret takes the rest of the value, as it can hold a `;` itself.
func redactAfterSemicolon(value string) string {
	parts := strings.Split(value, ";")
	for i := 1; i < len(parts); i++ {
		if key, _, ok := strings.Cut(parts[i], "="); ok && isSecretKey(key) {
			return strings.Join(append(parts[:i], key+"="+redactedValue), ";")
		}
	}

	return value
}

// redactValue treats the value of a query pair as a query string, or as a path with a query string when it starts with
// `/`, when it has a `?`, `#` or `&`, and as a text when it holds a `://`. A value that starts with a scheme is a text,
// and is cut to its host before it is decoded: after the decoding, a space or a quote in a secret would end the cut and
// leave the rest of the secret. A value goes through the pairs first, so a secret before a URL in it does not stay. The
// path of a value is not a key, so a word such as `token` in it hides nothing.
func redactValue(value string, depth int) string {
	if schemeStart.MatchString(value) {
		value = redactInText(value)
	}

	decoded := rawURLDecode(value)
	hasScheme := strings.Contains(decoded, "://")
	if depth > 0 && strings.ContainsAny(decoded, "?#&") && !schemeStart.MatchString(decoded) {
		prefix := "?"
		if strings.HasPrefix(decoded, "/") {
			prefix = ""
		}
		nested := strings.TrimPrefix(redactPairs(prefix+decoded, depth-1), prefix)
		if hasScheme {
			return redactInText(nested)
		}
		if nested != decoded {
			return nested
		}

		return value
	}
	if hasScheme {
		if depth > 0 {
			return redactPairs(redactInText(decoded), depth-1)
		}

		return redactInText(decoded)
	}

	return value
}

func redactQuery(query string) string {
	return strings.TrimPrefix(redactRequestURL("?"+query), "?")
}

// isSecretKey tells whether the value of a query key is secret. The key is compared in lower case, without `-`, `_`,
// `.`, `+` and spaces, and a key such as filter[code] or access_token?type counts when one of its segments does.
func isSecretKey(key string) bool {
	key = keySeparators.Replace(strings.ToLower(rawURLDecode(key)))
	segments := []string{key}
	if strings.ContainsAny(key, "[]?;") {
		segments = bracket.Split(key, -1)
	}
	if slices.ContainsFunc(segments, isSecretSegment) {
		return true
	}

	for _, fragment := range []string{
		"passw", "secret", "token", "authorization", "signature", "verifier", "credential", "apikey", "assertion",
		"samlresponse",
	} {
		if strings.Contains(key, fragment) {
			return true
		}
	}

	return false
}

func isSecretSegment(segment string) bool {
	switch segment {
	case "":
		return false
	case "auth", "authcode", "code", "devicecode", "jwt", "otp", "pass", "pwd", "sig", "state", "ticket", "usercode", "sid":
		return true
	}

	// The names of keys and sessions, such as api_key, AWSAccessKeyId and PHPSESSID.
	for _, suffix := range []string{"key", "keyid", "sessid", "session", "sessionid"} {
		if strings.HasSuffix(segment, suffix) {
			return true
		}
	}

	return false
}

// rawURLDecode decodes the valid %XX sequences and keeps an invalid one as it is, as PHP rawurldecode does. It does
// not turn `+` into a space.
func rawURLDecode(value string) string {
	if !strings.Contains(value, "%") {
		return value
	}

	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '%' && i+2 < len(value) && isHex(value[i+1]) && isHex(value[i+2]) {
			decoded.WriteByte(unhex(value[i+1])<<4 | unhex(value[i+2]))
			i += 2
			continue
		}
		decoded.WriteByte(value[i])
	}

	return decoded.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}
