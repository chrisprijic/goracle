package declare

import (
	"slices"
	"strings"
	"testing"
)

// Property has the ID and Owns fields of the goracle package's Property, so
// the fixture builds on its own.
type Property[H, V any] struct {
	ID   string
	Owns []string
}

func (p Property[H, V]) Run(t *testing.T) { t.Helper() }

type property = Property[int, int]

const file = "declare.go"

// A property declared as package data, with a constant entry.
var packaged = property{ID: "packaged", Owns: []string{file + "#A"}}

func TestPackageVar(t *testing.T) { packaged.Run(t) }

// An inline property whose list grows by assignment.
func TestInline(t *testing.T) {
	p := property{ID: "inline", Owns: []string{"declare.go#A"}}
	p.Owns = append(p.Owns, "declare.go#B")
	p.Run(t)
}

// An entry replaced by index.
func TestElement(t *testing.T) {
	p := property{ID: "element", Owns: []string{"declare.go#A"}}
	p.Owns[0] = file + "#D"
	p.Run(t)
}

// A wrapper that forwards a variadic parameter, called by two tests.
func check(t *testing.T, id string, owns ...string) {
	property{ID: id, Owns: owns}.Run(t)
}

func TestWrapperC(t *testing.T) { check(t, "c", "declare.go#C") }

func TestWrapperD(t *testing.T) { check(t, "d", "declare.go#D") }

// A table of positional rows.
func TestTable(t *testing.T) {
	cases := []struct {
		name string
		owns []string
	}{{"a", []string{"declare.go#A"}}, {name: "b", owns: []string{"declare.go#B"}}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { property{ID: tc.name, Owns: tc.owns}.Run(t) })
	}
}

// An options struct forwarded field by field, filled by a helper's result.
type spec struct {
	ID   string
	Owns []string
}

func run(t *testing.T, s spec) { property{ID: s.ID, Owns: s.Owns}.Run(t) }

func owned() []string {
	return slices.Concat([]string{"declare.go#C"}, []string{"declare.go#D"})
}

func TestSpec(t *testing.T) { run(t, spec{ID: "spec", Owns: owned()}) }

// A local closure helper.
func TestClosure(t *testing.T) {
	declareB := func(owns ...string) { property{ID: "closure", Owns: owns}.Run(t) }
	declareB("declare.go#B")
}

// A range over entries.
func TestRange(t *testing.T) {
	for _, entry := range []string{"declare.go#A", "declare.go#D"} {
		property{ID: entry, Owns: []string{entry}}.Run(t)
	}
}

// A wrapper reached through a function variable.
func viaValue(t *testing.T, owns []string) { property{ID: "value", Owns: owns}.Run(t) }

func TestFuncValue(t *testing.T) {
	f := viaValue
	f(t, []string{"declare.go#C"})
}

// Not declarations: an unreferenced property, an uncalled helper, a
// malformed test name, a benchmark, and a test without Owns.
var unused = property{ID: "unused", Owns: []string{"declare.go#C"}}

func uncalled(t *testing.T) { property{ID: "uncalled", Owns: []string{"declare.go#D"}}.Run(t) }

func Testlower(t *testing.T) { property{ID: "lower", Owns: []string{"declare.go#D"}}.Run(t) }

func BenchmarkOwns(b *testing.B) { _ = property{ID: "bench", Owns: []string{"declare.go#D"}} }

func TestPlain(t *testing.T) {
	if A() != 1 {
		t.Fatal("A")
	}
}

// Problems: a list computed outside the test files, and a wrapper called
// through a map index.
func TestDynamic(t *testing.T) {
	property{ID: "dynamic", Owns: strings.Fields("declare.go#A declare.go#B")}.Run(t)
}

var wrappers = map[string]func(*testing.T, []string){"value": viaValue}

func TestIndexed(t *testing.T) { wrappers["value"](t, []string{"declare.go#D"}) }

// A list type whose method builds the property from its receiver.
type entries []string

func (e entries) run(t *testing.T) { property{ID: "receiver", Owns: e}.Run(t) }

func TestReceiver(t *testing.T) { entries{"declare.go#D"}.run(t) }

// A wrapper passed to a closure that calls it before the closure itself is
// called.
func TestHigherOrder(t *testing.T) {
	each := func(declare func(*testing.T, string, ...string)) { declare(t, "each", "declare.go#A") }
	each(check)
}

// A variadic wrapper called without entries declares an empty list.
func only(t *testing.T, owns ...string) { property{ID: "only", Owns: owns}.Run(t) }

func TestNoEntries(t *testing.T) { only(t) }
