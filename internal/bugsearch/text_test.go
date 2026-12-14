package bugsearch

import (
	"path/filepath"
	"testing"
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
