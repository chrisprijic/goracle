package bugsearch

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"unicode"
	"unicode/utf16"
)

// Invalid UTF-8 decodes as upstream's TextDecoder decodes it: one U+FFFD per
// maximal invalid subpart. The wants were read from Node 26.
func TestDecodeLossyMatchesTextDecoder(t *testing.T) {
	for in, want := range map[string]string{
		"a\xe2\x82b":       "a\uFFFDb",
		"\xed\xa0\x80":     "\uFFFD\uFFFD\uFFFD",
		"\xf0\x9f\x98":     "\uFFFD",
		"\xff\xfe":         "\uFFFD\uFFFD",
		"\xc0\xaf":         "\uFFFD\uFFFD",
		"\xe0\x80\x80":     "\uFFFD\uFFFD\uFFFD",
		"\xf4\x90\x80\x80": "\uFFFD\uFFFD\uFFFD\uFFFD",
		"\xf0\x90\x80":     "\uFFFD",
		"\xe1\x80A":        "\uFFFDA",
		"\xef\xbf\xbd":     "\uFFFD",
	} {
		if got := decodeLossy([]byte(in)); got != want {
			t.Errorf("% x: got %+q, want %+q", in, got, want)
		}
	}
}

// strip and the regexps' whitespace class are one set, Python's, which
// holds 29 runes.
func TestPyWSIsOneSet(t *testing.T) {
	class := regexp.MustCompile(`^[` + pyWSClass + `]$`)
	n := 0
	for r := range unicode.MaxRune + 1 {
		if isPyWS(r) != class.MatchString(string(r)) {
			t.Errorf("%U: strip says %v and the class says otherwise", r, isPyWS(r))
		}
		if isPyWS(r) {
			n++
		}
	}
	if n != 29 {
		t.Fatalf("%d whitespace runes, want 29", n)
	}
}

// compareUTF16 orders text as JavaScript's sort does, by UTF-16 code units.
// The runes sit on each side of the boundaries where that order and UTF-8's
// byte order part ways.
func TestCompareUTF16MatchesJavaScript(t *testing.T) {
	runes := []rune{'a', 0x7f, 0x80, 0x7ff, 0x800, 0xd7ff, 0xe000, 0xff21, 0xfffd, 0xffff, 0x10000, 0x1f600, 0x10ffff}
	texts := []string{""}
	for _, a := range runes {
		texts = append(texts, string(a))
		for _, b := range runes {
			texts = append(texts, string([]rune{a, b}))
		}
	}
	for _, a := range texts {
		for _, b := range texts {
			want := slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
			if got := compareUTF16(a, b); got != want {
				t.Fatalf("%+q against %+q: got %d, want %d", a, b, got, want)
			}
		}
	}
	// Invalid UTF-8 still gets one order, so a sort of it is repeatable.
	for _, p := range [][2]string{{"\xff", "\xfe"}, {"\xef", "\xf0"}, {"\x80", "a"}} {
		if got, back := compareUTF16(p[0], p[1]), compareUTF16(p[1], p[0]); got == 0 || got != -back {
			t.Errorf("% x against % x: %d and %d", p[0], p[1], got, back)
		}
	}
}

// Keys hash JSON.stringify's text, so a verdict or run key is the one
// upstream computes. The want was read from Node 26.
func TestJSONTextMatchesJSONStringify(t *testing.T) {
	got := jsonText([]string{"a && b <x>", "\u2028\u2029", `\u2028`, "\b\f\x01\x7f", "é"})
	want := `["a && b <x>","` + "\u2028\u2029" + `","\\u2028","\b\f\u0001` + "\x7f" + `","é"]`
	if got != want {
		t.Fatalf("got  %+q\nwant %+q", got, want)
	}
}

// A tree folder has the name upstream gives it (trees.ts:79-87), shell
// operators in the tree setup included. The want was read from Node 26.
func TestTreeRepoDirMatchesUpstream(t *testing.T) {
	repo := &Repo{Manifest: Manifest{Name: "lib", TreeSetup: []string{"cd x && make <y>", "a\u2028b"}}, Snap: "/s/lib/snap"}
	if got := treeRepoDir("/t", repo, "abc"); got != filepath.Join("/t", "lib-c7514697") {
		t.Fatal(got)
	}
}
