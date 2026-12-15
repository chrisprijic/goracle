package bugsearch

import (
	"bytes"
	"cmp"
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
			// A maximal invalid subpart runs on while another byte could
			// still complete a rune.
			for n < len(b) && !utf8.FullRune(b[:n+1]) {
				n++
			}
		}
		sb.WriteRune(r)
		b = b[n:]
	}
	return sb.String()
}

// compareUTF16 orders a and b as JavaScript's sort does, by UTF-16 code
// units, so keys sort as upstream sorts them. UTF-8's byte order is code point
// order, and the two part only where runes above U+FFFF, led by bytes F0 to
// F4, meet runes from U+E000 to U+FFFF, led by EE or EF: UTF-16 puts the
// first before the second. Invalid UTF-8 still gets one fixed order.
func compareUTF16(a, b string) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	if i == len(a) || i == len(b) {
		return cmp.Compare(len(a), len(b))
	}
	x, y := a[i], b[i]
	if x >= 0xEE && y >= 0xEE && (x >= 0xF0) != (y >= 0xF0) {
		return cmp.Compare(y, x)
	}
	return cmp.Compare(x, y)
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
