// This oracle owns the declarations that Analyze reads from test files:
// which top-level tests write an Owns field, the entries each declares, and
// the tests whose Owns values it cannot read. It owns
// graph.go#Graph.Declarations and graph.go#Graph.Problems.
//
//	func TestX0(t *testing.T) {
//		_ = prop{Owns: []string{file + "#t0-const"}} // const file = "a.go"
//		register(t, "t0-wrap")                       // func register(t *testing.T, owns ...string) { _ = prop{Owns: owns} }
//		_ = prop{Owns: strings.Fields("t0-bad")}     // another package's call
//	}
//	g.Declarations()["TestX0"] // → [a.go#t0-const t0-wrap]
//	g.Problems()               // → one problem, for TestX0
//
// Why does TestX0 declare t0-wrap when its own text never writes it to
// Owns? The reader follows the test's reference tree into register and binds
// the variadic parameter to the trailing arguments of every call the tree
// makes, so a wrapper declares what its callers pass.
//
// Three parts decide a declaration. The tree is the test's text and the
// test-file units it reaches. The writes are the composite literal elements
// and assignments to a field named Owns of a string-slice type in that tree.
// The forms resolve each written value to constant strings: literals,
// constant concatenation, variables, parameters, field reads, append,
// slices.Concat, slices.Clone, conversions, an index into a list of lists,
// and a test-file function's result.
//
// The law, from docs/ownership.md, Declarations from tests: declarations (a
// top-level test is a key exactly when its tree writes Owns, with the sorted
// unique strings of its supported forms, and a form outside them records a
// problem for that test). Upstream declarations.mjs has the same law. Its
// compiler, budget, parse and call sub-laws read TypeScript and have no Go
// counterpart.
//
// The model unions the entries of the drawn forms and never parses Go. The
// driver renders a production file and a test file into a scratch module,
// calls Analyze, and records each declaration and the tests with problems.
//
// Limits: three tests in one internal test file. Function variables, method
// receivers, named results, external test packages and files that do not
// type-check are covered by declarations_test.go only.
package ownership_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// A form is one way a test writes Owns: the source it renders for test n,
// with tN, pkgN, helperN and N standing for n, and the entries it declares.
type form struct {
	Name    string
	Source  string
	Entries []string
}

// forms are the forms the grammar draws. The int field writes no
// declaration and the unsupported form records a problem.
var forms = []form{
	{"literal", `_ = prop{Owns: []string{"tN-literal"}}`, []string{"tN-literal"}},
	{"const", `_ = prop{Owns: []string{file + "#tN-const"}}`, []string{"a.go#tN-const"}},
	{"package var", `_ = prop{Owns: pkgN}`, []string{"tN-pkgvar"}},
	{"local", "local := []string{\"tN-local\"}\n\t_ = prop{Owns: local}", []string{"tN-local"}},
	{"append", `_ = prop{Owns: append([]string{"tN-append"}, "tN-appended")}`, []string{"tN-append", "tN-appended"}},
	{"concat", `_ = prop{Owns: slices.Concat([]string{"tN-concat1"}, []string{"tN-concat2"})}`, []string{"tN-concat1", "tN-concat2"}},
	{"clone", `_ = prop{Owns: slices.Clone([]string{"tN-clone"})}`, []string{"tN-clone"}},
	{"convert", `_ = prop{Owns: []string(names{"tN-convert"})}`, []string{"tN-convert"}},
	{"index", `_ = prop{Owns: [][]string{{"tN-index"}}[0]}`, []string{"tN-index"}},
	{"table", "for _, tc := range []row{{owns: []string{\"tN-table\"}}} {\n\t\t_ = prop{Owns: tc.owns}\n\t}", []string{"tN-table"}},
	{"wrapper", `register(t, "tN-wrap")`, []string{"tN-wrap"}},
	{"helper", `_ = prop{Owns: helperN()}`, []string{"tN-helper"}},
	{"assign", "var p prop\n\tp.Owns = []string{\"tN-assign\"}\n\t_ = p", []string{"tN-assign"}},
	{"duplicate", `_ = prop{Owns: []string{"tN-dup", "tN-dup"}}`, []string{"tN-dup"}},
	{"int field", `_ = other{Owns: N}`, nil},
	{"unsupported", `_ = prop{Owns: strings.Fields("tN-bad")}`, nil},
}

type declHistory struct {
	Tests [3][]int // the forms each test TestXn uses, as indexes into forms
}

type declView struct {
	Declared []string `json:",omitempty"` // "TestXn = entry,entry"
	Problems []string `json:",omitempty"` // the tests with a problem, "" for none
	Error    string   `json:",omitempty"`
}

func genDecl(t *goracle.Tape) declHistory {
	var h declHistory
	for n := range h.Tests {
		for f := range forms {
			if t.Intn(5) == 0 {
				h.Tests[n] = append(h.Tests[n], f)
			}
		}
	}
	return h
}

func expectDecl(h declHistory) goracle.Trace[declView] {
	var v declView
	for n, used := range h.Tests {
		var entries []string
		writes := false
		for _, f := range used {
			name := forms[f].Name
			writes = writes || name != "int field"
			if name == "unsupported" && !slices.Contains(v.Problems, test(n)) {
				v.Problems = append(v.Problems, test(n))
			}
			for _, e := range forms[f].Entries {
				entries = append(entries, strings.ReplaceAll(e, "tN", fmt.Sprintf("t%d", n)))
			}
		}
		if writes {
			slices.Sort(entries)
			v.Declared = append(v.Declared, test(n)+" = "+strings.Join(slices.Compact(entries), ","))
		}
	}
	return goracle.Trace[declView]{{Checkpoint: "declarations", Value: v}}
}

func test(n int) string { return fmt.Sprintf("TestX%d", n) }

// testFile renders the helpers every history shares, a function that is not
// a top-level test because its name continues in lowercase, and the tests.
func testFile(h declHistory) string {
	var b strings.Builder
	b.WriteString(`package p

import (
	"slices"
	"strings"
	"testing"
)

type prop struct{ Owns []string }

type other struct{ Owns int }

type row struct{ owns []string }

type names []string

const file = "a.go"

var _ = slices.Clone([]string(nil))

var _ = strings.Fields("")

func register(t *testing.T, owns ...string) { _ = prop{Owns: owns} }

func Testlower(t *testing.T) { _ = prop{Owns: []string{"not-a-test"}} }
`)
	for n, used := range h.Tests {
		fmt.Fprintf(&b, "\nvar pkg%d = []string{\"t%d-pkgvar\"}\n", n, n)
		fmt.Fprintf(&b, "\nfunc helper%d() []string { return []string{\"t%d-helper\"} }\n", n, n)
		fmt.Fprintf(&b, "\nfunc %s(t *testing.T) {\n", test(n))
		for _, f := range used {
			src := strings.NewReplacer("tN", fmt.Sprintf("t%d", n), "pkgN", fmt.Sprintf("pkg%d", n), "helperN", fmt.Sprintf("helper%d", n), "Owns: N", fmt.Sprintf("Owns: %d", n)).Replace(forms[f].Source)
			fmt.Fprintf(&b, "\t{\n\t%s\n\t}\n", strings.ReplaceAll(src, "\n", "\n\t"))
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func driveDecl(h declHistory, r *goracle.Recorder[declView]) error {
	g, err := scratch(map[string]string{"a.go": "package p\n\nfunc F() {}\n", "p_test.go": testFile(h)})
	if err != nil {
		r.Observe("declarations", declView{Error: err.Error()})
		return nil
	}
	var v declView
	declared := g.Declarations()
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		v.Declared = append(v.Declared, name+" = "+strings.Join(declared[name], ","))
	}
	for _, p := range g.Problems() {
		if !slices.Contains(v.Problems, p.Test) {
			v.Problems = append(v.Problems, p.Test)
		}
	}
	slices.Sort(v.Problems)
	r.Observe("declarations", v)
	return nil
}

func checkDecl(_ declHistory, got, want goracle.Trace[declView]) *goracle.Violation {
	if len(got) != 1 {
		return &goracle.Violation{Law: "declarations", Checkpoint: "declarations", Difference: fmt.Sprintf("the trace has %d checkpoints, want 1", len(got))}
	}
	return goracle.Differs("declarations", "declarations", got[0].Value, want[0].Value)
}

// reachedDecl reads the states from the history.
func reachedDecl(h declHistory, _, _ goracle.Trace[declView]) []string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, used := range h.Tests {
		switch {
		case len(used) == 0:
			add("no write")
		case len(used) == 1 && forms[used[0]].Name == "int field":
			add("only an int field")
		}
		for _, f := range used {
			switch forms[f].Name {
			case "unsupported":
				add("problem")
			case "wrapper":
				add("wrapper")
			case "table":
				add("field read")
			}
		}
	}
	return out
}

func formIndex(name string) int {
	return slices.IndexFunc(forms, func(f form) bool { return f.Name == name })
}

// The contract block's example.
var declContract = declHistory{Tests: [3][]int{{formIndex("const"), formIndex("wrapper"), formIndex("unsupported")}}}

var declarations = goracle.Property[declHistory, declView]{
	ID: "ownership-declarations",
	Law: goracle.Law{Name: "declarations",
		Statement: "For every test file of the grammar, Declarations has a key exactly for each top-level test whose reference tree writes a string-slice Owns field, mapped to the sorted unique strings of its supported forms, and Problems names exactly the tests that write a form outside them.",
		Authority: "docs/ownership.md, Declarations from tests. Upstream oracle-gaps declarations.mjs.",
		Limits:    "Three tests in one internal test file. Function variables, receivers, named results, external test packages and files that do not type-check are covered by declarations_test.go only."},
	Owns:     []string{"graph.go#Graph.Declarations", "graph.go#Graph.Problems", "load.go#Analyze"},
	Cases:    []goracle.Case[declHistory]{{Name: "contract example", History: declContract}},
	Generate: genDecl,
	Runs:     30,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"problem", "wrapper", "field read", "no write", "only an int field"},
	Constructed: []goracle.Construction[declHistory]{
		{Name: "every form", Enters: []string{"problem", "wrapper", "field read"}, Build: func(h declHistory) declHistory {
			h.Tests[0] = nil
			for f := range forms {
				h.Tests[0] = append(h.Tests[0], f)
			}
			return h
		}},
		{Name: "silent tests", Enters: []string{"no write", "only an int field"}, Build: func(h declHistory) declHistory {
			h.Tests[1], h.Tests[2] = []int{formIndex("int field")}, nil
			return h
		}},
	},
	Reached: reachedDecl,
	Model:   expectDecl,
	Driver:  driveDecl,
	Check:   checkDecl,
	Calibrations: []goracle.Calibration[declHistory, declView]{
		{Name: "wrapper argument dropped", Case: "contract example", Law: "declarations", Corrupt: func(t goracle.Trace[declView]) goracle.Trace[declView] {
			t[0].Value.Declared[0] = strings.TrimSuffix(t[0].Value.Declared[0], ",t0-wrap")
			return t
		}},
		{Name: "unsupported form passes silently", Case: "contract example", Law: "declarations", Corrupt: func(t goracle.Trace[declView]) goracle.Trace[declView] {
			t[0].Value.Problems = nil
			return t
		}},
		{Name: "lowercase test declared", Case: "contract example", Law: "declarations", Corrupt: func(t goracle.Trace[declView]) goracle.Trace[declView] {
			t[0].Value.Declared = append(t[0].Value.Declared, "Testlower = not-a-test")
			return t
		}},
	},
}

func TestDeclarationsOracle(t *testing.T) { declarations.Run(t) }
