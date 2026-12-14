// This oracle owns the -run pattern that replays one recorded test:
// evidence.Pattern turns a test name into the pattern that makes go test
// run that test and nothing beside it. It owns evidence.go#Pattern.
//
//	evidence.Pattern("TestT/a.b")       // → "^TestT$/^a\\.b$"
//	go test -run "^TestT$/^a\\.b$"      // → runs TestT/a.b, not TestT/axb or TestT/a.bc
//	evidence.Pattern("TestT/a(b|c)/d") // → "^TestT$/^a\\(b\\|c\\)$/^d$", one subtest named "a(b|c)/d" included
//
// Why does a pattern for TestT/a also run TestT/a/b? Go matches a pattern
// level by level and runs everything below a match, so a test's own
// subtests run with it. The bug-search and replay runners rely on exactly
// that, and on nothing else running.
//
// Three parts decide what runs. The test name is the full name go test
// prints, after it replaced spaces, escaped unprintable runes and numbered
// duplicates. The pattern quotes each slash-separated element and anchors
// it. The go test matcher splits the pattern on slashes outside brackets
// and parentheses and matches each level.
//
// The law, from docs/bug-search.md, Evidence contract, and
// docs/reference.md, Replay and fuzzing: test selection (go test -run
// Pattern(name) runs exactly the tests named name or below it).
//
// The model reads the names the unfiltered run printed and predicts, for
// each, the names at or below it. The driver compiles a scratch test binary
// whose subtests the history names, runs it once unfiltered and once per
// printed name with -test.run set to Pattern(name).
//
// Limits: two levels of subtests under one top-level test and one sibling
// top-level test. The pattern of a name go test never prints is not drawn.
package evidence_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

// A tree names the subtests of TestT: each entry is a subtest name followed
// by the names of its own subtests.
type tree [][]string

type selection struct {
	Listed []string            `json:",omitempty"` // what the unfiltered run printed
	Ran    map[string][]string `json:",omitempty"` // by name, what Pattern(name) ran
	Error  string              `json:",omitempty"`
}

var pieces = []string{"a", "b", ".", "(", ")", "|", "[", "]", "*", "+", "?", "$", "^", `\`, "/", "#", " ", "é", "x"}

func genName(t *goracle.Tape) string {
	var b strings.Builder
	for range 1 + t.Intn(3) {
		b.WriteString(pieces[t.Intn(len(pieces))])
	}
	return b.String()
}

func genTree(t *goracle.Tape) tree {
	var h tree
	for range 1 + t.Intn(4) {
		n := []string{genName(t)}
		for range t.Intn(3) {
			n = append(n, genName(t))
		}
		h = append(h, n)
	}
	return h
}

const childTest = `package p

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestT(t *testing.T) {
	var tree [][]string
	if err := json.Unmarshal([]byte(os.Getenv("ORACLE_TREE")), &tree); err != nil {
		t.Fatal(err)
	}
	for _, n := range tree {
		t.Run(n[0], func(t *testing.T) {
			if len(n) == 1 {
				fmt.Printf("RAN %q\n", t.Name())
			}
			for _, c := range n[1:] {
				t.Run(c, func(t *testing.T) { fmt.Printf("RAN %q\n", t.Name()) })
			}
		})
	}
}

func TestTail(t *testing.T) { fmt.Printf("RAN %q\n", t.Name()) }
`

// below predicts what -run Pattern(name) runs: the printed names at or
// below name.
func below(listed []string, name string) []string {
	var out []string
	for _, l := range listed {
		if l == name || strings.HasPrefix(l, name+"/") {
			out = append(out, l)
		}
	}
	return out
}

func expectSelection(_ tree, got goracle.Trace[selection]) goracle.Trace[selection] {
	if len(got) == 0 || got[0].Value.Error != "" {
		return goracle.Trace[selection]{{Checkpoint: "selection", Value: selection{}}}
	}
	listed := got[0].Value.Listed
	ran := map[string][]string{"TestT": below(listed, "TestT")}
	for _, l := range listed {
		ran[l] = below(listed, l)
	}
	return goracle.Trace[selection]{{Checkpoint: "selection", Value: selection{Listed: listed, Ran: ran}}}
}

// selectWith returns a driver that selects with pattern, so calibrations
// can substitute a faulty one.
func selectWith(pattern func(string) string) func(tree, *goracle.Recorder[selection]) error {
	return func(h tree, r *goracle.Recorder[selection]) error {
		tmp, err := os.MkdirTemp("", "pattern-oracle-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		for name, text := range map[string]string{"go.mod": "module example.org/p\n\ngo 1.26.0\n", "p_test.go": childTest} {
			if err := os.WriteFile(filepath.Join(tmp, name), []byte(text), 0o600); err != nil {
				return err
			}
		}
		build := exec.Command("go", "test", "-c", "-o", "child", ".")
		build.Dir, build.Env = tmp, append(os.Environ(), "GOWORK=off")
		if out, err := build.CombinedOutput(); err != nil {
			return fmt.Errorf("go test -c: %v: %s", err, out)
		}
		spec, err := json.Marshal(h)
		if err != nil {
			return err
		}
		run := func(filter string) ([]string, error) {
			cmd := exec.Command(filepath.Join(tmp, "child"), "-test.run="+filter)
			cmd.Env = append(os.Environ(), "ORACLE_TREE="+string(spec))
			out, err := cmd.Output()
			if err != nil {
				return nil, fmt.Errorf("-test.run=%s: %v: %s", filter, err, out)
			}
			var ran []string
			for sc := bufio.NewScanner(bytes.NewReader(out)); sc.Scan(); {
				if q, ok := strings.CutPrefix(sc.Text(), "RAN "); ok {
					name, err := strconv.Unquote(q)
					if err != nil {
						return nil, err
					}
					ran = append(ran, name)
				}
			}
			return ran, nil
		}
		listed, err := run("")
		if err != nil {
			r.Observe("selection", selection{Error: err.Error()})
			return nil
		}
		ran := map[string][]string{}
		for _, name := range append([]string{"TestT"}, listed...) {
			if ran[name], err = run(pattern(name)); err != nil {
				r.Observe("selection", selection{Error: err.Error()})
				return nil
			}
		}
		r.Observe("selection", selection{Listed: listed, Ran: ran})
		return nil
	}
}

// reachedSelection reads the states from the history.
func reachedSelection(h tree, _, _ goracle.Trace[selection]) []string {
	var out []string
	add := func(ok bool, s string) {
		if ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	// levels are the names that share a parent: the subtests of TestT, then
	// the subtests of each.
	levels := [][]string{nil}
	for _, n := range h {
		levels[0] = append(levels[0], n[0])
		levels = append(levels, n[1:])
		add(len(n) > 1, "nested")
	}
	for _, names := range levels {
		for i, a := range names {
			add(regexp.QuoteMeta(a) != a, "metacharacter")
			add(strings.Contains(a, "/"), "slash in a name")
			for _, b := range names[i+1:] {
				add(a == b, "duplicate name")
				add(a != b && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)), "prefix sibling")
			}
		}
	}
	return out
}

// unanchored quotes each element but lets it match inside a longer name.
func unanchored(test string) string {
	parts := strings.Split(test, "/")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}
	return strings.Join(parts, "/")
}

// unquoted anchors each element but leaves its metacharacters live.
func unquoted(test string) string {
	parts := strings.Split(test, "/")
	for i, s := range parts {
		parts[i] = "^" + s + "$"
	}
	return strings.Join(parts, "/")
}

var testSelection = goracle.Property[tree, selection]{
	ID: "evidence-pattern",
	Law: goracle.Law{Name: "test selection",
		Statement: "For every test tree of the grammar and every test name go test prints, go test -run Pattern(name) runs exactly the printed tests named name or below it.",
		Authority: "docs/bug-search.md, Evidence contract. docs/reference.md, Replay and fuzzing.",
		Limits:    "Two subtest levels under one top-level test, beside one sibling top-level test, with names from a fixed alphabet of letters, regular expression metacharacters, slash, hash, space and one non-ASCII letter."},
	Owns:     []string{"evidence.go#Pattern"},
	Cases:    []goracle.Case[tree]{{Name: "contract example", History: tree{{"a.b"}, {"axb"}, {"a.bc"}, {"a(b|c)/d"}, {"a(b|c)", "d"}}}},
	Generate: genTree,
	Runs:     8,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"metacharacter", "slash in a name", "nested", "duplicate name", "prefix sibling"},
	Constructed: []goracle.Construction[tree]{
		{Name: "collisions", Enters: []string{"duplicate name", "prefix sibling", "nested", "slash in a name", "metacharacter"}, Build: func(h tree) tree {
			return append(h, []string{"a", "x"}, []string{"a"}, []string{"ab"}, []string{"a/x"}, []string{"a.", "a", "a"})
		}},
	},
	Reached:        reachedSelection,
	ModelWithTrace: expectSelection,
	Driver:         selectWith(evidence.Pattern),
	Calibrations: []goracle.Calibration[tree, selection]{
		{Name: "element left unanchored", Case: "collisions", Law: "test selection", Driver: selectWith(unanchored)},
		{Name: "metacharacters left live", Case: "contract example", Law: "test selection", Driver: selectWith(unquoted)},
	},
}

func TestPatternOracle(t *testing.T) { testSelection.Run(t) }
