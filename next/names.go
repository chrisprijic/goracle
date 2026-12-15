package goracle

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"
)

// A raw name is upstream's spelling of an ID or unit, which PROPERTY and
// UNIT match. t.Run receives its subname, and Go then rewrites that into
// the final name.

var escaper = strings.NewReplacer("%", "%25", "/", "%2F", "#", "%23")

// subname escapes the characters Go reads in a subtest name: / splits it
// and #NN marks a duplicate. Escaping turns every raw % into %25, so no
// escaped nonempty name can equal %empty.
func subname(raw string) string {
	if raw == "" {
		return "%empty"
	}
	return escaper.Replace(raw)
}

// final is the name Go gives subname(raw) when no sibling took it first:
// spaces become _ and nonprintable runes are quoted, as testing.rewrite
// does in Go 1.26 (src/testing/match.go line 284).
func final(raw string) string {
	var b strings.Builder
	for _, r := range subname(raw) {
		switch {
		case isSpace(r):
			b.WriteByte('_')
		case !strconv.IsPrint(r):
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isSpace is testing's own isSpace.
func isSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a && unicode.IsSpace(r)
}

// claims holds the final names of the IDs registered under each live test,
// so a second Run on the same test cannot reuse one. A test's entry ends
// with its cleanup.
var claims = struct {
	sync.Mutex
	by map[*testing.T]map[string]string
}{by: make(map[*testing.T]map[string]string)}

// claimedBefore reports the raw ID that an earlier Run on t registered
// under raw's final name.
func claimedBefore(t *testing.T, raw string) (string, bool) {
	claims.Lock()
	defer claims.Unlock()
	prev, ok := claims.by[t][final(raw)]
	return prev, ok
}

// claim records the final names of raws under t.
func claim(t *testing.T, raws []string) {
	claims.Lock()
	defer claims.Unlock()
	names, live := claims.by[t]
	if !live {
		names = make(map[string]string)
		claims.by[t] = names
		t.Cleanup(func() {
			claims.Lock()
			defer claims.Unlock()
			delete(claims.by, t)
		})
	}
	for _, raw := range raws {
		names[final(raw)] = raw
	}
}

// shellHex are the characters upstream's rerunPatternOf turns into "."
// because no shell reads them safely in a printed argument
// (oracle-property.ts line 2332). Go writes each as an RE2 hex escape, so
// the pattern stays exact.
const shellHex = "\"%!‘’‚‛"

// pattern is the -run filter that selects exactly the test named name, a
// leaf's own t.Name(). Go splits names and patterns at /, so each element
// is anchored and quoted on its own.
func pattern(name string) string {
	elems := strings.Split(name, "/")
	for i, e := range elems {
		var b strings.Builder
		for _, r := range regexp.QuoteMeta(e) {
			switch {
			case r < 0x100 && (strings.ContainsRune(shellHex, r) || !strconv.IsPrint(r)):
				fmt.Fprintf(&b, `\x%02X`, r)
			case strings.ContainsRune(shellHex, r) || !strconv.IsPrint(r):
				fmt.Fprintf(&b, `\x{%04X}`, r)
			default:
				b.WriteRune(r)
			}
		}
		elems[i] = "^" + b.String() + "$"
	}
	return strings.Join(elems, "/")
}
