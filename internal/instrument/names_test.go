package instrument_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
)

// instrumented builds the overlay for the named files of the package in dir.
// It returns the overlay specification for go build and the sites.
func instrumented(t *testing.T, dir string, names ...string) (string, []instrument.Mutation) {
	t.Helper()
	files := map[string][]byte{}
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = b
	}
	graph, err := ownership.Analyze(dir)
	if err != nil {
		t.Fatal(err)
	}
	overlay, sites, err := instrument.Build(graph, files)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	replace := map[string]string{}
	for name, b := range overlay {
		replace[filepath.Join(dir, name)] = filepath.Join(out, name)
		if err := os.WriteFile(filepath.Join(out, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	spec, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(out, "overlay.json")
	if err := os.WriteFile(path, spec, 0600); err != nil {
		t.Fatal(err)
	}
	return path, sites
}

// The names an overlay declares are shared by the whole package: two files
// each alias a shadowed type, and a third file already owns the site package's
// name, the first import name and the first alias.
var named = map[string]string{
	"a.go": `package names

import (
	"strings"

	"example.org/names/dep"
)

type node struct{ n int }
type Holder struct{ node node }

func A() Holder { node := node{n: 1}; return Holder{node: node} }

// The overlay imports iter to name the sequence, the first name it reserves.
func Fields(s string) (n int) {
	for range strings.SplitSeq(s, ",") {
		n++
	}
	return n
}

// The type of h is unexported from a package this file does not import.
func Unexported() int { h := dep.Make(); return h.N }

// The type of c.Level has no name here, and the operand carries it.
func Next(c dep.Cfg) int { return int(c.Level + 1) }

// Neither operand carries the type, and the count of a shift is a uint.
func Wide(c *dep.Cfg, n uint) uint64 { c.Level = 1<<n - 1; return 1 << (1<<n - 1) }
`,
	"b.go": `package names

type leaf struct{ n int }
type Box struct{ leaf leaf }

func B() Box { leaf := leaf{n: 2}; return Box{leaf: leaf} }

// A local type spelled like the one B aliases, hidden by a variable.
func C() int {
	type leaf struct{ s string }
	mk := func(v leaf) leaf { return v }
	v := leaf{s: "x"}
	{
		leaf := 3
		w := mk(v)
		return len(w.s) + leaf
	}
}
`,
	"c.go":       "package names\n\nvar __og, __og_1 = 1, 1\n\ntype __og_T1 int\n",
	"sub/sub.go": "package sub\n\ntype hidden struct{ N int }\n\nfunc Make() hidden { return hidden{N: 5} }\n",
	"dep/dep.go": "package dep\n\nimport \"example.org/names/sub\"\n\ntype level int\n\ntype Cfg struct{ Level level }\n\nvar Make = sub.Make\n",
	"x_test.go": `package names

import (
	"testing"

	"example.org/names/dep"
)

func TestNames(t *testing.T) {
	c := dep.Cfg{}
	if A().node.n != 1 || B().leaf.n != 2 || C() != 4 || Unexported() != 5 || Fields("a,b") != 2 {
		t.Fatal("changed a value")
	}
	if Wide(&c, 3) != 128 || Next(c) != 8 || Wide(&c, 64) != 0 {
		t.Fatal("changed arithmetic")
	}
}
`,
}

func TestOverlayNames(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	named["go.mod"] = "module example.org/names\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + root + "\n"
	for name, text := range named {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	spec, sites := instrumented(t, dir, "a.go", "b.go")
	aliased, counts := 0, map[string]int{}
	for _, s := range sites {
		if s.Operator == "arithmetic-swap" {
			counts[s.Function]++
		}
		switch {
		case s.Operator == "field-drop" && (s.From == "node" || s.From == "leaf"):
			aliased++
		case s.Function == "Unexported" && s.Operator == "value-zero":
			t.Error("named a type that its package does not export")
		case s.Function == "C" && s.From == "mk(v)":
			t.Error("named a local type through another type's alias")
		}
	}
	if counts["Next"] != 1 || counts["Wide"] != 1 {
		t.Errorf("arithmetic sites %v, want one in Next and the shift count in Wide", counts)
	}
	if aliased != 2 {
		t.Errorf("%d of 2 sites whose type a local variable shadows", aliased)
	}
	cmd := exec.Command("go", "test", "-count=1", "-vet=off", "-overlay", spec, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
}
