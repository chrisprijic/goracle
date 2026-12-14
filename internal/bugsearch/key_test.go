package bugsearch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseKeyReadsBugLinesFlagsAndLookalikes(t *testing.T) {
	text := strings.Join([]string{
		"# header | not a bug",
		"A1 | first | Allowed(0) | abcdef1 1234567890abcdef1234567890abcdef123456789 | family: boundary",
		"A2\t| defaced and deadbeef0 words | abcdef1x abc_1234567 ABCDEF1234 | weak (fails for another reason) | Contaminated",
		"  A3 | indented",
		"* A4** | bulleted",
		"- A5 | dashed",
		"a6 | lowercase id is no bug line",
		"A7|no fix　",
	}, "\n")
	k, err := ParseKey(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []Bug{
		{ID: "A1", Line: "A1 | first | Allowed(0) | abcdef1 1234567890abcdef1234567890abcdef123456789 | family: boundary", HexWords: []string{"abcdef1"}},
		{ID: "A2", Line: "A2\t| defaced and deadbeef0 words | abcdef1x abc_1234567 ABCDEF1234 | weak (fails for another reason) | Contaminated", HexWords: []string{"defaced", "deadbeef0"}, Flags: []KeyFlag{Weak, Contaminated}},
		{ID: "A7", Line: "A7|no fix"},
	}
	if !reflect.DeepEqual(k.Bugs, want) {
		t.Fatalf("bugs:\n%#v\nwant:\n%#v", k.Bugs, want)
	}
	if !reflect.DeepEqual(k.Lookalikes, []string{"A3 | indented", "* A4** | bulleted", "- A5 | dashed"}) {
		t.Fatalf("lookalikes %q", k.Lookalikes)
	}
	if _, err := ParseKey("B1 | a |\nB2 | b |\nB1 | c |\nB2 | d |\nB1 | e |"); err == nil || err.Error() != "key repeats bug ids: B1, B2" {
		t.Fatalf("repeats: %v", err)
	}
}

func TestReadKeyDecodesLikeThePythonRunner(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ANSWER-KEY.md")
	if err := os.WriteFile(p, []byte("\xef\xbb\xbfB1 | bad \xff byte | abcdef1 |\r\nB2 | cr |\rB3 | x |"), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := ReadKey(p)
	if err != nil {
		t.Fatal(err)
	}
	if k.Lines["B1"] != "B1 | bad � byte | abcdef1 |" || k.Lines["B2"] != "B2 | cr |" || len(k.Bugs) != 3 {
		t.Fatalf("%#v", k)
	}
	if _, err := ReadKey(filepath.Join(t.TempDir(), "missing.md")); err == nil || !strings.Contains(err.Error(), "missing.md") {
		t.Fatalf("missing key: %v", err)
	}
}

func TestFixShasKeepsOnlyCommitsOfTheClone(t *testing.T) {
	order := []SHA{"abcdef1000000000000000000000000000000000", "deadbeef00000000000000000000000000000000", "abcdef2000000000000000000000000000000000"}
	b := Bug{HexWords: []string{"abcdef2", "defaced", "abcdef1", "abcdef2000"}}
	if got := fixShas(b, order); !reflect.DeepEqual(got, []SHA{order[2], order[0]}) {
		t.Fatalf("got %v", got)
	}
}

func TestPythonTextHelpers(t *testing.T) {
	if got := pyStrip("\u0085\x1c x \u3000\u200b"); got != "x \u3000\u200b" {
		t.Fatalf("strip %q", got)
	}
	if got := codePointSlice("ab😀cd", 3); got != "ab😀" {
		t.Fatalf("slice %q", got)
	}
	if (ExitStatus{TimedOut: true}).repr() != "'T'" || (ExitStatus{Code: -9}).repr() != "-9" {
		t.Fatal("repr")
	}
}

// A bug's flags are its key line's with the manifest's lists merged in,
// sorted, as upstream gives them (key.ts:185-190). A bug with no fix keeps
// its flags.
func TestKeyClassesMergeFlags(t *testing.T) {
	repo := &Repo{Manifest: Manifest{Weak: []BugID{"B1", "B2"}, Contaminated: []BugID{"B2"}}}
	bugs := []Bug{{ID: "B1", Flags: []KeyFlag{Weak}}, {ID: "B2"}, {ID: "B3", Flags: []KeyFlag{Weak, Contaminated}}, {ID: "B4"}}
	kc, err := keyClasses(t.Context(), repo, nil, nil, bugs, nil)
	want := map[BugID][]KeyFlag{"B1": {Weak}, "B2": {Contaminated, Weak}, "B3": {Contaminated, Weak}}
	if err != nil || !reflect.DeepEqual(kc.Flags, want) {
		t.Fatalf("flags %v %v", kc.Flags, err)
	}
}
