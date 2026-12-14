// This oracle owns static ownership: which units an Owns entry reaches and
// which entries Validate refuses, read from source by ownership.Analyze. It
// owns graph.go#Graph.Owns, graph.go#Graph.Validate and load.go#Analyze.
//
//	g, _ := ownership.Analyze(dir)
//	g.Owns([]string{"a.go#F0"}, "b.go", "F3")  // → true: F0 calls F1, which calls F3
//	g.Owns([]string{"a.go#F0"}, "b.go", "B.M") // → true: F0 calls M through interface I
//	g.Owns([]string{"a.go#F0"}, "a.go", "")    // → false: a declaration owns no site outside a unit
//	g.Owns([]string{"a.go"}, "a.go", "")       // → true: a file entry owns its whole file only
//	g.Validate([]string{"b.go#A"})             // → error: a type is not a unit
//
// Why does F0 own B.M when it only ever builds an A? A call through an
// interface can reach the method of every package type that implements it,
// and static ownership cannot tell which value arrives, so it takes all of
// them. A file entry, by contrast, follows nothing.
//
// Three parts decide ownership. The units are the functions, methods and
// package variables of each production file. The edges are the references
// in a unit's text: a call, a function value, a read of a variable whose
// initializer holds functions, an interface call, a conversion to an
// interface. The tree is everything an entry's unit reaches through edges.
//
// The laws, from docs/ownership.md, Entry forms and Reference tree: call
// tree ownership (a declaration entry owns exactly the units its tree
// reaches, a file entry exactly the sites of its file) and entry validation
// (an entry is refused exactly when its file is no production file of the
// package or names no unit of it). Upstream owners.mjs has the same two.
//
// The model computes reachability over the drawn references and never
// parses Go. The driver renders the package into a scratch module, calls
// Analyze, and records Owns for every entry against every unit and the
// sites outside units, then Validate for a fixed pool of entries.
//
// Limits: one package of two files with five functions, two methods and one
// table variable, which never holds a function that reads it back, since Go
// refuses that initialization cycle. Generics, embedding, aliases, closures, returns and sends
// to interfaces are covered by ownership_test.go only.
package ownership_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/ownership"
)

// Units 0 to 4 are F0 to F4, 5 is A.M, 6 is B.M, 7 is the table tbl.
var unitNames = []string{"F0", "F1", "F2", "F3", "F4", "A.M", "B.M", "tbl"}

func fileOf(u int) string {
	if u <= 2 || u == 7 {
		return "a.go"
	}
	return "b.go"
}

type ref struct {
	Kind string // call, value, table, iface or method
	To   int    // the function a call or value names
}

type graphHistory struct {
	Refs  [7][]ref // the references in the bodies of units 0 to 6
	Table []int    // the functions tbl holds
}

type graphView struct {
	Owned   []string `json:",omitempty"`
	Refused []string `json:",omitempty"`
	Error   string   `json:",omitempty"`
}

func genGraph(t *goracle.Tape) graphHistory {
	var h graphHistory
	for u := range h.Refs {
		for range t.Intn(3) {
			r := ref{Kind: []string{"call", "call", "value", "table", "iface", "method"}[t.Intn(6)]}
			if r.Kind == "call" || r.Kind == "value" {
				r.To = t.Intn(5)
			}
			h.Refs[u] = append(h.Refs[u], r)
		}
	}
	for f := range 5 {
		if t.Intn(4) == 0 {
			h.Table = append(h.Table, f)
		}
	}
	return acyclic(h)
}

// acyclic drops from the table each function whose initialization
// references lead back to tbl, which Go refuses as an initialization
// cycle. Calls, values, table reads and static method calls are such
// references, a call through an interface is not.
func acyclic(h graphHistory) graphHistory {
	h.Table = slices.DeleteFunc(slices.Clone(h.Table), func(f int) bool {
		seen := map[int]bool{}
		var reads func(int) bool
		reads = func(u int) bool {
			if seen[u] {
				return false
			}
			seen[u] = true
			for _, r := range h.Refs[u] {
				if r.Kind == "table" || (r.Kind == "call" || r.Kind == "value") && reads(r.To) || r.Kind == "method" && reads(5) {
					return true
				}
			}
			return false
		}
		return reads(f)
	})
	return h
}

// reach is the model of a tree: a call or value reaches its function, a
// table read reaches tbl and so what tbl holds, an interface call reaches M
// on both A and B, and a method call on A reaches A.M.
func reach(h graphHistory, root int) map[int]bool {
	seen := map[int]bool{}
	var walk func(int)
	walk = func(u int) {
		if seen[u] {
			return
		}
		seen[u] = true
		if u == 7 {
			for _, f := range h.Table {
				walk(f)
			}
			return
		}
		for _, r := range h.Refs[u] {
			switch r.Kind {
			case "call", "value":
				walk(r.To)
			case "table":
				walk(7)
			case "iface":
				walk(5)
				walk(6)
			case "method":
				walk(5)
			}
		}
	}
	walk(root)
	return seen
}

// entries are the two files and every unit, named as Owns names them.
func entries() []string {
	out := []string{"a.go", "b.go"}
	for i, n := range unitNames {
		out = append(out, fileOf(i)+"#"+n)
	}
	return out
}

// targets are the sites to ask about: every unit, then the empty symbol of
// a site outside any unit in each file.
func targets() [][2]string {
	var out [][2]string
	for i, n := range unitNames {
		out = append(out, [2]string{fileOf(i), n})
	}
	return append(out, [2]string{"a.go", ""}, [2]string{"b.go", ""})
}

var candidates = []string{"a.go", "a.go#F0", "a.go#tbl", "b.go#A.M", "b.go#A", "b.go#I", "a.go#F3", "a.go#Nope", "a.go#", "c.go", "p_test.go", "sub/a.go"}

func expectGraph(h graphHistory) goracle.Trace[graphView] {
	var owned []string
	for _, entry := range entries() {
		file, name, named := strings.Cut(entry, "#")
		var tree map[int]bool
		if named {
			tree = reach(h, slices.Index(unitNames, name))
		}
		for _, t := range targets() {
			u := slices.Index(unitNames, t[1])
			if (!named && t[0] == file) || (named && u >= 0 && tree[u]) {
				owned = append(owned, entry+" > "+t[0]+"#"+t[1])
			}
		}
	}
	var refused []string
	for _, c := range candidates {
		file, name, named := strings.Cut(c, "#")
		u := slices.Index(unitNames, name)
		if file != "a.go" && file != "b.go" || named && (u < 0 || fileOf(u) != file) {
			refused = append(refused, c)
		}
	}
	return goracle.Trace[graphView]{{Checkpoint: "owns", Value: graphView{Owned: owned}}, {Checkpoint: "validate", Value: graphView{Refused: refused}}}
}

func body(h graphHistory, u int) string {
	var b strings.Builder
	for i, r := range h.Refs[u] {
		switch r.Kind {
		case "call":
			fmt.Fprintf(&b, "\tF%d()\n", r.To)
		case "value":
			fmt.Fprintf(&b, "\tf%d := F%d\n\t_ = f%d\n", i, r.To, i)
		case "table":
			b.WriteString("\t_ = tbl\n")
		case "iface":
			fmt.Fprintf(&b, "\tvar i%d I = A{}\n\ti%d.M()\n", i, i)
		case "method":
			b.WriteString("\tA{}.M()\n")
		}
	}
	return b.String()
}

func renderGraph(h graphHistory) map[string]string {
	var table []string
	for _, f := range h.Table {
		table = append(table, fmt.Sprintf("%q: F%d", fmt.Sprint(f), f))
	}
	a := "package p\n\nvar tbl = map[string]func(){" + strings.Join(table, ", ") + "}\n"
	for f := range 3 {
		a += fmt.Sprintf("\nfunc F%d() {\n%s}\n", f, body(h, f))
	}
	b := "package p\n\ntype I interface{ M() }\n\ntype A struct{}\n\ntype B struct{}\n"
	b += "\nfunc (A) M() {\n" + body(h, 5) + "}\n\nfunc (B) M() {\n" + body(h, 6) + "}\n"
	for f := 3; f < 5; f++ {
		b += fmt.Sprintf("\nfunc F%d() {\n%s}\n", f, body(h, f))
	}
	return map[string]string{"a.go": a, "b.go": b, "p_test.go": "package p\n"}
}

// scratch writes a module with the given files and analyzes it.
func scratch(files map[string]string) (*ownership.Graph, error) {
	tmp, err := os.MkdirTemp("", "ownership-oracle-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	files["go.mod"] = "module example.org/p\n\ngo 1.26.0\n"
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	g, err := ownership.Analyze(dir)
	if err != nil {
		// The scratch directory differs per run, the rest of the error does not.
		return nil, errors.New(strings.ReplaceAll(err.Error(), dir, "$DIR"))
	}
	return g, nil
}

func driveGraph(h graphHistory, r *goracle.Recorder[graphView]) error {
	g, err := scratch(renderGraph(h))
	if err != nil {
		r.Observe("owns", graphView{Error: err.Error()})
		return nil
	}
	var owned []string
	for _, entry := range entries() {
		for _, t := range targets() {
			if g.Owns([]string{entry}, t[0], t[1]) {
				owned = append(owned, entry+" > "+t[0]+"#"+t[1])
			}
		}
	}
	var refused []string
	for _, c := range candidates {
		if g.Validate([]string{c}) != nil {
			refused = append(refused, c)
		}
	}
	r.Observe("owns", graphView{Owned: owned})
	r.Observe("validate", graphView{Refused: refused})
	return nil
}

func checkGraph(_ graphHistory, got, want goracle.Trace[graphView]) *goracle.Violation {
	laws := map[string]string{"owns": "call tree ownership", "validate": "entry validation"}
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i].Checkpoint != want[i].Checkpoint {
			cp := "end"
			if i < len(want) {
				cp = want[i].Checkpoint
			}
			return &goracle.Violation{Law: laws[cp], Checkpoint: cp, Difference: "the trace has another checkpoint here"}
		}
		if v := goracle.Differs(want[i].Checkpoint, laws[want[i].Checkpoint], got[i].Value, want[i].Value); v != nil {
			return v
		}
	}
	return nil
}

// reachedGraph reads the states from the history.
func reachedGraph(h graphHistory, _, _ goracle.Trace[graphView]) []string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for u, refs := range h.Refs {
		for _, r := range refs {
			switch {
			case r.Kind == "iface":
				add("interface dispatch")
			case r.Kind == "table" && len(h.Table) > 0:
				add("table read")
			case r.Kind == "value":
				add("function value")
			}
			if (r.Kind == "call" || r.Kind == "value") && reach(h, r.To)[u] {
				add("cycle")
			}
		}
		for v := range reach(h, u) {
			if v != 7 && fileOf(v) != fileOf(u) {
				add("cross file")
			}
		}
	}
	return out
}

// The contract block's example: F0 calls F1 and M through I, F1 calls F3.
var graphContract = graphHistory{Refs: [7][]ref{0: {{Kind: "call", To: 1}, {Kind: "iface"}}, 1: {{Kind: "call", To: 3}}}}

var callTree = goracle.Property[graphHistory, graphView]{
	ID: "ownership-call-tree",
	Law: goracle.Law{Name: "call tree ownership",
		Statement: "For every package of the grammar, an Owns entry naming a unit owns exactly the units its static reference tree reaches, an entry naming a file owns exactly the sites of that file including those outside any unit, and Validate refuses exactly the entries whose file is no production file of the package or whose name is no unit of that file.",
		Authority: "docs/ownership.md, Entry forms and Reference tree. Upstream oracle-gaps owners.mjs.",
		Limits:    "Two files, five functions, two methods of one interface and one table variable. Generics, embedding, aliases and escapes through returns, sends and arguments are covered by ownership_test.go only."},
	Owns:     []string{"graph.go#Graph.Owns", "graph.go#Graph.Validate", "load.go#Analyze"},
	Cases:    []goracle.Case[graphHistory]{{Name: "contract example", History: graphContract}},
	Generate: genGraph,
	Runs:     40,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"interface dispatch", "table read", "function value", "cycle", "cross file"},
	Constructed: []goracle.Construction[graphHistory]{
		{Name: "dispatch through a table", Enters: []string{"interface dispatch", "table read", "cross file"}, Build: func(h graphHistory) graphHistory {
			h.Refs[2] = append(h.Refs[2], ref{Kind: "table"})
			h.Refs[4] = []ref{{Kind: "iface"}} // an interface call is no initialization reference
			if !slices.Contains(h.Table, 4) {
				h.Table = append(h.Table, 4)
			}
			return acyclic(h)
		}},
		{Name: "value cycle", Enters: []string{"function value", "cycle"}, Build: func(h graphHistory) graphHistory {
			h.Refs[3] = append(h.Refs[3], ref{Kind: "value", To: 3})
			return h
		}},
	},
	Reached: reachedGraph,
	Model:   expectGraph,
	Driver:  driveGraph,
	Check:   checkGraph,
	Calibrations: []goracle.Calibration[graphHistory, graphView]{
		{Name: "interface call reaches one method", Case: "contract example", Law: "call tree ownership", Corrupt: func(t goracle.Trace[graphView]) goracle.Trace[graphView] {
			t[0].Value.Owned = slices.DeleteFunc(t[0].Value.Owned, func(s string) bool { return s == "a.go#F0 > b.go#B.M" })
			return t
		}},
		{Name: "declaration owns sites outside units", Case: "contract example", Law: "call tree ownership", Corrupt: func(t goracle.Trace[graphView]) goracle.Trace[graphView] {
			t[0].Value.Owned = append(t[0].Value.Owned, "a.go#F0 > a.go#")
			return t
		}},
		{Name: "type accepted as a unit", Case: "contract example", Law: "entry validation", Corrupt: func(t goracle.Trace[graphView]) goracle.Trace[graphView] {
			t[1].Value.Refused = slices.DeleteFunc(t[1].Value.Refused, func(s string) bool { return s == "b.go#A" })
			return t
		}},
	},
}

func TestCallTreeOracle(t *testing.T) { callTree.Run(t) }
