package bugsearch

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"unicode/utf8"
)

// The text rules below reproduce how the original Python runner read text,
// so keys and judge inputs read the same: invalid UTF-8 becomes U+FFFD,
// "\r\n" and "\r" become "\n", and strip and \s use Python's whitespace set.

// pyWSClass is Python's str.isspace() set as a regexp class body.
const pyWSClass = `\t\n\v\f\r\x{1c}-\x{1f} \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func isPyWS(r rune) bool {
	switch {
	case r >= '\t' && r <= '\r', r >= 0x1c && r <= 0x1f, r == ' ', r == 0x85, r == 0xa0, r == 0x1680,
		r >= 0x2000 && r <= 0x200a, r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000:
		return true
	}
	return false
}

func pyStrip(s string) string { return strings.TrimFunc(s, isPyWS) }

// decodeLossy decodes UTF-8 as TextDecoder does (text.ts:13): each maximal
// invalid subpart becomes one U+FFFD.
func decodeLossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			n = invalidPrefix(b)
		}
		sb.WriteRune(r)
		b = b[n:]
	}
	return sb.String()
}

// invalidPrefix is the length of the maximal invalid subpart that starts b,
// which holds no valid sequence at its start: a lead byte with the
// continuation bytes that could still have completed it, else one byte.
func invalidPrefix(b []byte) int {
	need, lo, hi := 0, byte(0x80), byte(0xBF)
	switch c := b[0]; {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c == 0xF4:
		need, hi = 3, 0x8F
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	}
	n := 1
	for n <= need && n < len(b) && b[n] >= lo && b[n] <= hi {
		n, lo, hi = n+1, 0x80, 0xBF
	}
	return n
}

// jsonText is JSON.stringify's text for v, as upstream hashes keys with it:
// no HTML escaping, and U+2028 and U+2029 written as themselves.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	out := strings.TrimSuffix(b.String(), "\n")
	if !strings.Contains(out, `\u202`) {
		return out
	}
	// Outside strings JSON has no backslash, so reading escapes from the left is exact.
	var sb strings.Builder
	for i := 0; i < len(out); i++ {
		switch {
		case out[i] != '\\':
			sb.WriteByte(out[i])
		case strings.HasPrefix(out[i:], `\u2028`):
			sb.WriteRune('\u2028')
			i += 5
		case strings.HasPrefix(out[i:], `\u2029`):
			sb.WriteRune('\u2029')
			i += 5
		default:
			sb.WriteString(out[i : i+2])
			i++
		}
	}
	return sb.String()
}

func universalNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func readTextLossy(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return universalNewlines(decodeLossy(b)), nil
}

// codePointSlice is Python's s[:n]: the first n code points.
func codePointSlice(s string, n int) string {
	i := 0
	for at := range s {
		if i == n {
			return s[:at]
		}
		i++
	}
	return s
}
