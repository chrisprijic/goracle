package declarations

import (
	"reflect"
	"testing"
)

// Read gives each top-level test's entries as plain data.
func TestRead(t *testing.T) {
	d, err := Read("../testdata/meter")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"TestWork": {"meter.go#Sum"}, "TestProgress": {"meter.go#Stop"}}
	if len(d.Problems) != 0 || !reflect.DeepEqual(d.Tests, want) {
		t.Fatalf("%+v", d)
	}
}

// ReadFile reads one file's syntax: its entries, its last problem, and each
// candidate registration call with the class of each declaration's Owns.
func TestReadFile(t *testing.T) {
	src := `package p

const owner = "a.go#B"

var shared = goracle.Property[int, goracle.Trace]{ID: "shared", Owns: []string{"a.go#A", owner}}

func TestA(t *testing.T) {
	empty := goracle.Property[int, goracle.Trace]{Owns: []string{}}
	goracle.Run(t, shared, empty, goracle.Property[int, goracle.Trace]{ID: "none"}, build())
	cfg.Run(t, &goracle.Property[int, goracle.Trace]{Owns: names}, P{}, P{1})
	t.Run("sub", func(t *testing.T) { goracle.Run(t, t) })
}
`
	f, err := ReadFile("a_test.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, c := range f.Calls {
		call := c.Config + ":" + src[c.Start:c.Start+len(c.Config)]
		for _, a := range c.Arguments {
			call += " " + string(a.List) + ":" + a.Binding + ":" + src[a.Start:a.End]
		}
		calls = append(calls, call)
	}
	want := []string{
		"goracle:goracle named:shared:shared empty::empty missing::goracle.Property[int, goracle.Trace]{ID: \"none\"} unknown::build()",
		"cfg:cfg named::&goracle.Property[int, goracle.Trace]{Owns: names} missing::P{} unknown::P{1}",
		"goracle:goracle unknown::t",
	}
	if !f.OracleFile || !reflect.DeepEqual(f.Entries, []string{"a.go#A", "a.go#B"}) || f.Problem != "its Owns list is not a literal list, so the gap check cannot read what it owns" || !reflect.DeepEqual(calls, want) {
		t.Fatalf("%+v\n%q", f, calls)
	}
}
