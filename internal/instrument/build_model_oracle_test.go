package instrument_test

import (
	"fmt"
	"sort"
	"strings"

	"github.com/chrisprijic/goracle"
)

// The renderer and model of the instrument oracle. See the law block in
// build_oracle_test.go. The renderer maps a history to source text and
// records where each node starts. The driver writes that text, and the model
// reads the positions. Neither calls the instrumenter.

// node is an int or bool expression of the history grammar.
type node struct {
	Kind string // "lit", "var", "bool", "not" or "bin"
	Op   string // for "bin": + - < <= > >= == != && ||
	Val  int    // for "lit"
	Name string // for "var": a or b
	B    bool   // for "bool"
	L, R *node
}

// fn renders as
//
//	func Fi(ctx context.Context, a, b int) int {
//		goracle.Probe(ctx, "sample#probe", Probe) // only when Probe is set
//		if Cond {
//			return Then
//		}
//		return Else
//	}
type fn struct {
	Probe, Cond, Then, Else *node
}

type program struct {
	Funcs  []fn
	Shadow bool // declare the identifier the instrumenter would use first
}

// placed is a node with the column where it starts and, for an operator,
// the column of the operator token.
type placed struct {
	n                    *node
	fn, line, col, opCol int
	text                 string
}

// layout is the rendered program: its text, the nodes of every Cond, Then
// and Else in post-order (a node's children come before it), each return
// value, and each if condition.
type layout struct {
	text                  string
	nodes, returns, conds []placed
}

// render writes the program with pad blank lines after the imports.
func render(p program, pad int) layout {
	var b strings.Builder
	line := 1
	emit := func(s string) {
		b.WriteString(s)
		line += strings.Count(s, "\n")
	}
	emit("package main\n\nimport (\n\t\"context\"\n")
	if hasProbe(p) {
		emit("\n\t\"github.com/chrisprijic/goracle\"\n")
	}
	emit(")\n" + strings.Repeat("\n", pad))
	if p.Shadow {
		emit("\nvar __og = 0\n")
	}
	var l layout
	nodes := &l.nodes
	for i, f := range p.Funcs {
		emit(fmt.Sprintf("\nfunc F%d(ctx context.Context, a, b int) int {\n", i))
		if f.Probe != nil {
			text, _ := expression(f.Probe, i, line, 0, nil)
			emit("\tgoracle.Probe(ctx, \"sample#probe\", " + text + ")\n")
		}
		text, at := expression(f.Cond, i, line, len("\tif ")+1, nodes)
		l.conds = append(l.conds, at)
		emit("\tif " + text + " {\n")
		text, at = expression(f.Then, i, line, len("\t\treturn ")+1, nodes)
		l.returns = append(l.returns, at)
		emit("\t\treturn " + text + "\n\t}\n")
		text, at = expression(f.Else, i, line, len("\treturn ")+1, nodes)
		l.returns = append(l.returns, at)
		emit("\treturn " + text + "\n}\n")
	}
	l.text = b.String()
	return l
}

func hasProbe(p program) bool {
	for _, f := range p.Funcs {
		if f.Probe != nil {
			return true
		}
	}
	return false
}

// expression renders n starting at column col and appends its nodes in
// post-order when out is not nil. Binary expressions are parenthesized.
func expression(n *node, fn, line, col int, out *[]placed) (string, placed) {
	at := placed{n: n, fn: fn, line: line, col: col}
	switch n.Kind {
	case "lit":
		at.text = fmt.Sprint(n.Val)
	case "var":
		at.text = n.Name
	case "bool":
		at.text = fmt.Sprint(n.B)
	case "not":
		inner, _ := expression(n.L, fn, line, col+1, out)
		at.text, at.opCol = "!"+inner, col
	case "bin":
		left, _ := expression(n.L, fn, line, col+1, out)
		at.opCol = col + 1 + len(left) + 1
		right, _ := expression(n.R, fn, line, at.opCol+len(n.Op)+1, out)
		at.text = "(" + left + " " + n.Op + " " + right + ")"
	}
	if out != nil {
		*out = append(*out, at)
	}
	return at.text, at
}

// constant reports whether the type checker folds n: it reads no variable.
func constant(n *node) bool {
	switch n.Kind {
	case "var":
		return false
	case "lit", "bool":
		return true
	case "not":
		return constant(n.L)
	}
	return constant(n.L) && constant(n.R)
}

var swapped = map[string]string{"==": "!=", "!=": "==", "<": "<=", "<=": "<", ">": ">=", ">=": ">", "&&": "||", "||": "&&", "+": "-", "-": "+"}

// site is a mutation as the report describes it.
type site struct {
	Line, Column             int
	Operator, From, To, Func string
	Evidence                 string `json:",omitempty"`
}

func (s site) key() string { return fmt.Sprintf("%d:%d:%s", s.Line, s.Column, s.Operator) }

// planned is a promised site with the node it changes, or the function whose
// if it forces.
type planned struct {
	site
	node   *node
	ifStmt int
}

// expectSites applies docs/instrument.md's operator table to the grammar:
// numeric + and - swap unless folded, comparisons and && || swap unless
// folded, every ! drops, every boolean literal flips, every if is forced
// both ways at its condition, and every return of a value that is not a
// folded zero returns zero. A probe's arguments are never mutated.
func expectSites(p program) []planned {
	l := render(p, 0)
	var out []planned
	add := func(at placed, col int, op, from, to string, n *node, ifStmt int) planned {
		s := planned{site{Line: at.line, Column: col, Operator: op, From: from, To: to, Func: fmt.Sprintf("F%d", at.fn)}, n, ifStmt}
		out = append(out, s)
		return s
	}
	for _, at := range l.nodes {
		n := at.n
		switch {
		case n.Kind == "bool":
			add(at, at.col, "bool-flip", at.text, fmt.Sprint(!n.B), n, -1)
		case n.Kind == "not":
			add(at, at.opCol, "drop-not", "!", "", n, -1)
		case n.Kind == "bin" && !constant(n):
			op := "binary-swap"
			if n.Op == "+" || n.Op == "-" {
				op = "arithmetic-swap"
			}
			add(at, at.opCol, op, n.Op, swapped[n.Op], n, -1)
			left, _ := expression(n.L, 0, 0, 0, nil)
			right, _ := expression(n.R, 0, 0, 0, nil)
			if left == right && (n.Op == "<" || n.Op == ">") {
				out[len(out)-1].Evidence = "boundary: tie" // only a tie tells < from <=
			}
		}
	}
	for i, at := range l.conds {
		add(at, at.col, "if-true", at.text, "true", nil, i)
		add(at, at.col, "if-false", at.text, "false", nil, i)
	}
	for _, at := range l.returns {
		if !constant(at.n) || evaluate(at.n, 0, 0, nil) != 0 {
			add(at, at.col, "return-zero", at.text, "zero", at.n, -1)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// evaluate computes n with inputs a and b. When active is a site of n's
// tree, that one node changes as the operator table says. Booleans are 0 and
// 1.
func evaluate(n *node, a, b int, active *planned) int {
	on := active != nil && active.node == n
	switch n.Kind {
	case "lit":
		return n.Val
	case "var":
		if n.Name == "a" {
			return a
		}
		return b
	case "bool":
		return truth(n.B != on)
	case "not":
		if on {
			return evaluate(n.L, a, b, active)
		}
		return 1 - evaluate(n.L, a, b, active)
	}
	op := n.Op
	if on {
		op = swapped[op]
	}
	x, y := evaluate(n.L, a, b, active), evaluate(n.R, a, b, active)
	switch op {
	case "+":
		return x + y
	case "-":
		return x - y
	case "&&":
		return truth(x == 1 && y == 1)
	case "||":
		return truth(x == 1 || y == 1)
	case "<":
		return truth(x < y)
	case "<=":
		return truth(x <= y)
	case ">":
		return truth(x > y)
	case ">=":
		return truth(x >= y)
	case "==":
		return truth(x == y)
	}
	return truth(x != y)
}

func truth(v bool) int {
	if v {
		return 1
	}
	return 0
}

// inputs are the arguments main passes to every function, in this order.
var inputs = [][2]int{{-1, -1}, {-1, 0}, {-1, 1}, {0, -1}, {0, 0}, {0, 1}, {1, -1}, {1, 0}, {1, 1}}

// results is what main prints: for each input, each function's value.
func results(p program, active *planned) []int {
	var out []int
	for _, in := range inputs {
		for i, f := range p.Funcs {
			cond := evaluate(f.Cond, in[0], in[1], active) == 1
			if active != nil && active.ifStmt == i {
				cond = active.Operator == "if-true"
			}
			ret := f.Else
			if cond {
				ret = f.Then
			}
			v := evaluate(ret, in[0], in[1], active)
			if active != nil && active.Operator == "return-zero" && active.node == ret {
				v = 0 // the expression is evaluated, then zero is returned
			}
			out = append(out, v)
		}
	}
	return out
}

// expectBuild is the model: the promised sites, well-formed IDs and stable
// keys for each, and the program's output with no site active and with each
// site active.
func expectBuild(p program) goracle.Trace[observed] {
	sites := expectSites(p)
	var public []site
	for _, s := range sites {
		public = append(public, s.site)
	}
	want := goracle.Trace[observed]{{Checkpoint: "sites", Value: observed{Sites: public}}}
	var shapes []string
	for range sites {
		shapes = append(shapes, "ok")
	}
	want = append(want, goracle.Observation[observed]{Checkpoint: "ids and keys", Value: observed{Shapes: shapes}})
	want = append(want, goracle.Observation[observed]{Checkpoint: "inactive", Value: observed{Output: results(p, nil)}})
	for i := range sites {
		want = append(want, goracle.Observation[observed]{Checkpoint: "active " + sites[i].key(), Value: observed{Output: results(p, &sites[i])}})
	}
	return want
}
