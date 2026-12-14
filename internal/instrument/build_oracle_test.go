// This oracle owns the build overlay that goracle gaps compiles: which
// mutation sites instrument.Build reports for a source file, the IDs and
// stable keys it gives them, and what the compiled overlay computes with no
// site or one site selected by ORACLE_MUTANT. It owns build.go#Build.
//
//	if (!(a < b) && true) { return (a + 1) }; return b
//	instrument.Build(graph, src)       // → binary-swap < at 4:9, drop-not at 4:5, bool-flip at 4:17, ...
//	run overlay, ORACLE_MUTANT=""      // → the original results for every a and b
//	run overlay, ORACLE_MUTANT=<&& id> // → the results of the same source with || in its place
//	Build after two blank lines above  // → every key unchanged, every line two later
//
// Why does (1 < 2) get no site while !true gets two? The type checker folds
// a comparison of constants, and Go requires constants in places the
// instrumenter cannot see from one expression, so folded comparisons and
// arithmetic are left alone. A negation or a boolean literal is rewritten
// wherever it appears: the operator table names no exception for them.
//
// Three parts decide the result. The table maps each Go form to its
// operator and replacement. The position names a site by file, line and
// column, with the operator added when several sites start at one column,
// such as an if's condition that starts with !. The anchor keys a site by
// its function, operator and enclosing statement, so new lines above it
// keep the key.
//
// The laws, from the operator table and ID rules of docs/instrument.md:
// operator enumeration (exactly the promised sites, with their operator,
// from, to, function and boundary evidence), switch semantics (the overlay
// computes the original results when no site is active, and exactly the
// one change when one is) and key stability (IDs name their position,
// keys are unique, and keys survive lines added above and a function added
// below).
//
// The model renders the history itself, so it knows where every node
// starts, then applies the table and evaluates the expressions with the
// one change. The driver writes the source into a scratch module, runs
// ownership.Analyze and Build, compiles the overlay with go build -overlay,
// and records the sites, the ID and key checks, and the printed results of
// nine inputs under every site. One property judges the three laws, each
// at its own checkpoint, because each history compiles a program.
//
// Limits: int and bool expressions in one if and two returns per
// function. Loops, calls, struct fields, increments, assignments, floats
// and generics are covered by TestTypedOverlay, not by this oracle.
package instrument_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
)

type observed struct {
	Sites  []site   `json:",omitempty"`
	Shapes []string `json:",omitempty"`
	Output []int    `json:",omitempty"`
	Error  string   `json:",omitempty"`
}

func lit(v int) *node                 { return &node{Kind: "lit", Val: v} }
func variable(name string) *node      { return &node{Kind: "var", Name: name} }
func not(n *node) *node               { return &node{Kind: "not", L: n} }
func bin(op string, l, r *node) *node { return &node{Kind: "bin", Op: op, L: l, R: r} }

func genInt(t *goracle.Tape, depth int) *node {
	switch k := t.Intn(3); {
	case k == 2 && depth > 0:
		return bin([]string{"+", "-"}[t.Intn(2)], genInt(t, depth-1), genInt(t, depth-1))
	case k == 1:
		return variable([]string{"a", "b"}[t.Intn(2)])
	default:
		return lit(t.Intn(3))
	}
}

// genBool draws literals, negations, comparisons of ints, and && or ||, so
// folded and unfolded forms and shared start columns all occur.
func genBool(t *goracle.Tape, depth int) *node {
	switch k := t.Intn(4); {
	case k == 0 || depth == 0:
		if t.Intn(3) == 0 {
			return &node{Kind: "bool", B: t.Bool()}
		}
		return bin([]string{"<", "<=", ">", ">=", "==", "!="}[t.Intn(6)], genInt(t, 1), genInt(t, 1))
	case k == 1:
		return not(genBool(t, depth-1))
	case k == 2:
		return bin([]string{"&&", "||"}[t.Intn(2)], genBool(t, depth-1), genBool(t, depth-1))
	default:
		return bin([]string{"<", "<=", ">", ">=", "==", "!="}[t.Intn(6)], genInt(t, depth), genInt(t, depth))
	}
}

func genProgram(t *goracle.Tape) program {
	p := program{Shadow: t.Intn(4) == 0}
	for range 1 + t.Intn(3) {
		f := fn{Cond: genBool(t, 2), Then: genInt(t, 2), Else: genInt(t, 2)}
		if t.Intn(4) == 0 {
			f.Probe = genBool(t, 1)
		}
		p.Funcs = append(p.Funcs, f)
	}
	return p
}

func mainSource(funcs int) string {
	var calls []string
	for i := range funcs {
		calls = append(calls, fmt.Sprintf("F%d(ctx, a, b)", i))
	}
	return `package main

import (
	"context"
	"encoding/json"
	"os"
)

func main() {
	ctx := context.Background()
	var out []int
	for _, a := range []int{-1, 0, 1} {
		for _, b := range []int{-1, 0, 1} {
			out = append(out, ` + strings.Join(calls, ", ") + `)
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
`
}

// analyze writes the source and returns Build's overlay and sites.
func analyze(dir, text string) (map[string][]byte, []instrument.Mutation, error) {
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(text), 0o600); err != nil {
		return nil, nil, err
	}
	graph, err := ownership.Analyze(dir)
	if err != nil {
		return nil, nil, err
	}
	return instrument.Build(graph, map[string][]byte{"sample.go": []byte(text)})
}

func keyOf(m instrument.Mutation) string {
	return fmt.Sprintf("%d:%d:%s", m.Line, m.Column, m.Operator)
}

// shapes checks each site's ID and key against the ID rules, and its key
// against the build of the same source two lines lower with one more
// function below.
func shapes(ms, moved []instrument.Mutation) []string {
	ids, keys, at := map[string]int{}, map[string]int{}, map[[2]int]int{}
	for _, m := range ms {
		ids[m.ID]++
		keys[m.Key]++
		at[[2]int{m.Line, m.Column}]++
	}
	var out []string
	for _, m := range ms {
		pos := fmt.Sprintf("sample.go:%d:%d", m.Line, m.Column)
		shape := "ok"
		switch {
		case ids[m.ID] > 1 || m.ID != pos && (at[[2]int{m.Line, m.Column}] == 1 || m.ID != pos+":"+m.Operator):
			shape = "id " + m.ID
		case keys[m.Key] > 1 || !strings.HasPrefix(m.Key, "sample.go#"+m.Function+":"+m.Operator+":"):
			shape = "key " + m.Key
		default:
			shape = "unstable key " + m.Key
			for _, n := range moved {
				if n.Key == m.Key && n.Line == m.Line+2 && n.Column == m.Column && n.Operator == m.Operator && n.From == m.From && n.To == m.To {
					shape = "ok"
				}
			}
		}
		out = append(out, shape)
	}
	return out
}

func run(dir, mutant string) observed {
	cmd := exec.Command(filepath.Join(dir, "prog"))
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "ORACLE_MUTANT="+mutant)
	out, err := cmd.Output()
	if err != nil {
		return observed{Error: fmt.Sprintf("%v: %s", err, out)}
	}
	var o observed
	if err := json.Unmarshal(out, &o.Output); err != nil {
		return observed{Error: err.Error()}
	}
	return o
}

// driveBuild runs the real analysis and instrumenter on the rendered source
// and the real Go toolchain on the overlay, then the program once per site.
func driveBuild(p program, r *goracle.Recorder[observed]) error {
	tmp, err := os.MkdirTemp("", "instrument-oracle-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	// The go command names files by their real path. An overlay keyed by a
	// symlinked temporary path would silently not apply.
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return err
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		return err
	}
	mod := "module example.org/sample\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\n\nreplace github.com/chrisprijic/goracle => " + root + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSource(len(p.Funcs))), 0o600); err != nil {
		return err
	}
	overlay, ms, err := analyze(dir, render(p, 0).text)
	if err != nil {
		r.Observe("sites", observed{Error: err.Error()})
		return nil
	}
	sort.Slice(ms, func(i, j int) bool { return keyOf(ms[i]) < keyOf(ms[j]) })
	var public []site
	for _, m := range ms {
		public = append(public, site{Line: m.Line, Column: m.Column, Operator: m.Operator, From: m.From, To: m.To, Func: m.Function, Evidence: m.Evidence})
	}
	r.Observe("sites", observed{Sites: public})
	below := p
	below.Funcs = append(append([]fn(nil), p.Funcs...), fn{Cond: not(&node{Kind: "bool"}), Then: variable("a"), Else: variable("b")})
	_, moved, err := analyze(dir, render(below, 2).text)
	if err != nil {
		return err
	}
	r.Observe("ids and keys", observed{Shapes: shapes(ms, moved)})
	generated := filepath.Join(dir, "generated.txt")
	if err := os.WriteFile(generated, overlay["sample.go"], 0o600); err != nil {
		return err
	}
	spec, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(dir, "sample.go"): generated}})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "overlay.json"), spec, 0o600); err != nil {
		return err
	}
	build := exec.Command("go", "build", "-overlay=overlay.json", "-o", "prog", ".")
	build.Dir, build.Env = dir, append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := build.CombinedOutput(); err != nil {
		r.Observe("inactive", observed{Error: fmt.Sprintf("build: %v: %s", err, out)})
		return nil
	}
	r.Observe("inactive", run(dir, ""))
	for _, m := range ms {
		r.Observe("active "+keyOf(m), run(dir, m.ID))
	}
	return nil
}

// lawAt names the law a checkpoint belongs to.
func lawAt(checkpoint string) string {
	switch {
	case checkpoint == "sites":
		return "operator enumeration"
	case checkpoint == "ids and keys":
		return "key stability"
	}
	return "switch semantics"
}

func checkBuild(_ program, got, want goracle.Trace[observed]) *goracle.Violation {
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i].Checkpoint != want[i].Checkpoint {
			cp := "end"
			if i < len(want) {
				cp = want[i].Checkpoint
			}
			return &goracle.Violation{Law: lawAt(cp), Checkpoint: cp, Difference: "the trace has another checkpoint here"}
		}
		if v := goracle.Differs(want[i].Checkpoint, lawAt(want[i].Checkpoint), got[i].Value, want[i].Value); v != nil {
			return v
		}
	}
	return nil
}

// reachedBuild reads the states from the history.
func reachedBuild(p program, _, _ goracle.Trace[observed]) []string {
	var out []string
	add := func(s string) {
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	var walk func(n *node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		if n.Kind == "bin" && n.Op != "+" && n.Op != "-" && n.Op != "&&" && n.Op != "||" && constant(n) {
			add("folded comparison")
		}
		if n.Kind == "bin" && (n.Op == "<" || n.Op == ">") && !constant(n) {
			left, _ := expression(n.L, 0, 0, 0, nil)
			right, _ := expression(n.R, 0, 0, 0, nil)
			if left == right {
				add("tie")
			}
		}
		walk(n.L)
		walk(n.R)
	}
	for _, f := range p.Funcs {
		walk(f.Cond)
		walk(f.Then)
		walk(f.Else)
		if f.Probe != nil {
			add("probe")
		}
		if f.Cond.Kind == "not" || f.Cond.Kind == "bool" {
			add("shared position")
		}
		for _, ret := range []*node{f.Then, f.Else} {
			if constant(ret) && evaluate(ret, 0, 0, nil) == 0 {
				add("folded zero return")
			}
		}
	}
	if p.Shadow {
		add("shadowed alias")
	}
	return out
}

// The contract block's example.
var contract = program{Funcs: []fn{{Cond: bin("&&", not(bin("<", variable("a"), variable("b"))), &node{Kind: "bool", B: true}),
	Then: bin("+", variable("a"), lit(1)), Else: variable("b")}}}

var overlayBuild = goracle.Property[program, observed]{
	ID: "instrument-overlay",
	Law: goracle.Law{Name: "operator enumeration",
		Statement: "For every program of the grammar, Build reports exactly the sites the operator table promises. The overlay computes the original results with no site active and exactly the one change with one site active. IDs name their position, keys are unique, and keys survive lines added above and a function added below.",
		Authority: "docs/instrument.md, Operators and the ID and stable key rules. docs/gaps.md, Scope.",
		Limits:    "Int and bool expressions, one if and two returns per function, up to three functions. Other operators are covered by TestTypedOverlay only."},
	Owns:     []string{"build.go#Build"},
	Cases:    []goracle.Case[program]{{Name: "contract example", History: contract}},
	Generate: genProgram,
	Runs:     4,
	Seeds:    []uint64{11},
	Bases:    1,
	Timeout:  90 * time.Second,
	States:   []string{"shared position", "tie", "folded comparison", "folded zero return", "probe", "shadowed alias"},
	Constructed: []goracle.Construction[program]{
		{Name: "edge forms", Enters: []string{"shared position", "tie", "folded comparison", "folded zero return"}, Build: func(p program) program {
			f := p.Funcs[0]
			f.Cond = not(bin("&&", bin("<", variable("a"), variable("a")), bin("<", lit(1), lit(2))))
			f.Then = bin("-", lit(1), lit(1))
			p.Funcs = append([]fn{f}, p.Funcs[1:]...)
			return p
		}},
		{Name: "probe and shadow", Enters: []string{"probe", "shadowed alias"}, Build: func(p program) program {
			f := p.Funcs[0]
			f.Probe = bin(">", variable("a"), variable("b"))
			p.Funcs, p.Shadow = append([]fn{f}, p.Funcs[1:]...), true
			return p
		}},
	},
	Reached: reachedBuild,
	Model:   expectBuild,
	Driver:  driveBuild,
	Check:   checkBuild,
	Calibrations: []goracle.Calibration[program, observed]{
		{Name: "negation left unmutated", Case: "edge forms", Law: "operator enumeration", Corrupt: func(t goracle.Trace[observed]) goracle.Trace[observed] {
			for i, s := range t[0].Value.Sites {
				if s.Operator == "drop-not" {
					t[0].Value.Sites = append(t[0].Value.Sites[:i:i], t[0].Value.Sites[i+1:]...)
					break
				}
			}
			return t
		}},
		{Name: "inactive overlay changes a result", Case: "contract example", Law: "switch semantics", Corrupt: func(t goracle.Trace[observed]) goracle.Trace[observed] {
			t[2].Value.Output[0]++
			return t
		}},
		{Name: "key moves with its line", Case: "contract example", Law: "key stability", Corrupt: func(t goracle.Trace[observed]) goracle.Trace[observed] {
			t[1].Value.Shapes[0] = "unstable key"
			return t
		}},
	},
}

func TestOverlayOracle(t *testing.T) { overlayBuild.Run(t) }
