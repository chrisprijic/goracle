package ownership

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestDeclarations(t *testing.T) {
	g := analyze(t, "testdata/declare")
	got := g.Declarations()
	want := map[string][]string{
		"TestPackageVar":  {"declare.go#A"},
		"TestInline":      {"declare.go#A", "declare.go#B"},
		"TestElement":     {"declare.go#A", "declare.go#D"},
		"TestWrapperC":    {"declare.go#C"},
		"TestWrapperD":    {"declare.go#D"},
		"TestTable":       {"declare.go#A", "declare.go#B"},
		"TestSpec":        {"declare.go#C", "declare.go#D"},
		"TestClosure":     {"declare.go#B"},
		"TestRange":       {"declare.go#A", "declare.go#D"},
		"TestFuncValue":   {"declare.go#C"},
		"TestExternal":    {"declare.go#B"},
		"TestReceiver":    {"declare.go#D"},
		"TestHigherOrder": {"declare.go#A"},
		"TestNoEntries":   nil,
		"TestDynamic":     nil,
		"TestIndexed":     nil,
	}
	for _, test := range slices.Sorted(maps.Keys(want)) {
		entries, ok := got[test]
		if !ok || !equal(entries, want[test]) {
			t.Errorf("Declarations()[%s] = %q (present %v), want %q", test, entries, ok, want[test])
		}
	}
	for test := range got {
		if _, ok := want[test]; !ok {
			t.Errorf("Declarations() has %s: %q, which declares nothing", test, got[test])
		}
	}
	if err := g.Validate(slices.Concat(slices.Collect(maps.Values(got))...)); err != nil {
		t.Errorf("declared entries do not validate: %v", err)
	}
	problems := map[string]bool{}
	for _, p := range g.Problems() {
		problems[p.Test] = true
		if !strings.HasPrefix(p.Position, "declare_test.go:") {
			t.Errorf("problem %v is not placed in declare_test.go", p)
		}
	}
	if !problems["TestDynamic"] || !problems["TestIndexed"] || len(problems) != 2 {
		t.Errorf("Problems() = %v, want one each for TestDynamic and TestIndexed", g.Problems())
	}
}

func TestDeclarationsReturnACopy(t *testing.T) {
	g := analyze(t, "testdata/declare")
	g.Declarations()["TestPackageVar"][0] = "changed"
	if got := g.Declarations()["TestPackageVar"]; !equal(got, []string{"declare.go#A"}) {
		t.Errorf("Declarations() after a caller's write = %q", got)
	}
}

// Broken test files never stop the production analysis, and every test
// that still parses keeps its declarations.
func TestBrokenTests(t *testing.T) {
	dir := module(t, map[string]string{
		"p.go": "package fixture\n\nfunc F() int { return G() }\n\nfunc G() int { return 1 }\n",
		"good_test.go": `package fixture

import "testing"

type spec struct{ Owns []string }

func (spec) run(t *testing.T) {}

func TestGood(t *testing.T) { spec{Owns: []string{"p.go#F"}}.run(t) }
`,
		"bad_test.go": `package fixture

import "testing"

func TestBad(t *testing.T) {
	undefinedHelper(t)
	spec{Owns: []string{"p.go#G"}}.run(t)
}
`,
		"syntax_test.go": `package fixture

import "testing"

func TestSyntax(t *testing.T) { spec{Owns: []string{"p.go#F"}
`,
		"external_test.go": `package fixture_test

import (
	"testing"

	"nonexistent.example/missing"
)

type options struct{ Owns []string }

func TestExternal(t *testing.T) {
	missing.Run(t, options{Owns: []string{"p.go#F", "p.go#G"}})
	_ = missing.Property{Owns: []string{"p.go#G"}}
}
`,
	})
	g, err := Analyze(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Owns([]string{"p.go#F"}, "p.go", "G") {
		t.Error("the production call tree is lost when tests are broken")
	}
	want := map[string][]string{
		"TestGood":     {"p.go#F"},
		"TestBad":      {"p.go#G"},
		"TestExternal": {"p.go#F", "p.go#G"},
	}
	got := g.Declarations()
	if len(got) != len(want) {
		t.Errorf("Declarations() = %q, want %q", got, want)
	}
	for test, entries := range want {
		if !equal(got[test], entries) {
			t.Errorf("Declarations()[%s] = %q, want %q", test, got[test], entries)
		}
	}
	files := map[string]bool{}
	for _, p := range g.Problems() {
		file, _, _ := strings.Cut(p.Position, ":")
		files[file] = true
	}
	for _, file := range []string{"syntax_test.go", "bad_test.go", "external_test.go"} {
		if !files[file] {
			t.Errorf("Problems() = %v, want one in %s", g.Problems(), file)
		}
	}
}

func TestDeclarationsWithoutTests(t *testing.T) {
	g, err := Analyze(t.Context(), module(t, map[string]string{"p.go": "package fixture\n\nfunc F() {}\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Declarations(); len(got) != 0 {
		t.Errorf("Declarations() = %v, want none", got)
	}
	if !g.Owns([]string{"p.go#F"}, "p.go", "F") {
		t.Error("an entry does not own itself")
	}
}

// A helper package that imports the package under test shares it with the
// external tests: from export data without internal tests, and rebuilt
// from source against the internal tests' package with them. Either way the
// external test type-checks and reads cleanly.
func TestTestVariantDependencies(t *testing.T) {
	files := func(internal bool) map[string]string {
		m := map[string]string{
			"p.go":           "package fixture\n\ntype Thing struct{}\n\nfunc (Thing) Do() int { return 1 }\n",
			"ptest/ptest.go": "package ptest\n\nimport \"fixture\"\n\ntype Spec struct{ Owns []string }\n\nfunc Check(t fixture.Thing) int { return t.Do() }\n",
			"p_test.go": `package fixture_test

import (
	"testing"

	"fixture"
	"fixture/ptest"
)

func TestThing(t *testing.T) {
	_ = ptest.Check(fixture.Thing{})
	_ = ptest.Spec{Owns: owned}
}
`,
		}
		if internal {
			m["p_test.go"] += "\nvar owned = fixture.Owned\n"
			m["export_test.go"] = "package fixture\n\nvar Owned = []string{\"p.go#Thing.Do\"}\n"
		} else {
			m["p_test.go"] += "\nvar owned = []string{\"p.go#Thing.Do\"}\n"
		}
		return m
	}
	for _, internal := range []bool{false, true} {
		g, err := Analyze(t.Context(), module(t, files(internal)))
		if err != nil {
			t.Fatal(err)
		}
		if p := g.Problems(); len(p) != 0 {
			t.Errorf("internal tests %v: Problems() = %v, want none", internal, p)
		}
		if got := g.Declarations()["TestThing"]; !equal(got, []string{"p.go#Thing.Do"}) {
			t.Errorf("internal tests %v: Declarations()[TestThing] = %q", internal, got)
		}
	}
}
