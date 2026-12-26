package oraclelint

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// shape says whose test body a function registers: none, one its caller
// passes (parameter), or one it writes (own). A larger shape wins.
type shape uint8

const (
	shapeNone shape = iota
	shapeParameter
	shapeOwn
)

// summary is what calling a function does to the test that runs it. The
// rules read a helper in another file or package through its summary.
// judges and guard leave out the bodies of the subtests it writes, which
// are judged where they are written.
type summary struct {
	judges    bool // fails the test by its own assertion
	guard     bool // ends with a setup guard that no registration follows
	registers bool
	guarded   bool
	shape     shape
	skip      string
	skipper   string
}

// unit reports whether a test body judges by itself, so it is a unit test.
func (s summary) unit() bool { return s.judges || s.guard }

type ambientRead struct{ call, through string }

// memo holds one answer per function body, and per generator declaration,
// for a lint run. One under computation answers zero, so recursion ends.
type memo struct {
	summaries  map[*ast.BlockStmt]*summary
	ambient    map[*ast.BlockStmt]*ambientRead
	generators map[ast.Node]*ambientRead
}

func newMemo() memo {
	return memo{summaries: make(map[*ast.BlockStmt]*summary), ambient: make(map[*ast.BlockStmt]*ambientRead), generators: make(map[ast.Node]*ambientRead)}
}

type callKind uint8

const (
	callOther    callKind = iota
	callSkip              // t.Skip, t.Skipf, t.SkipNow
	callProperty          // goracle.Run, Config.Run, or p.Fuzz
	callSubtest           // t.Run(name, body)
	callJudge             // t.Error and friends, or a call the loader cannot read that gets t
	callHelper            // a function the loader can read
)

type call struct {
	kind   callKind
	name   string
	props  []*ast.CompositeLit // the property literals a registration shows
	helper *fn
}

// classify says what a call does to a test, as every rule reads it. A
// registration is a call of the framework's Run, Config.Run, or Fuzz,
// whatever its arguments are.
func (l *loader) classify(f *File, c *ast.CallExpr) call {
	if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
		if t := l.testingParam(f, sel.X); t != "" {
			switch sel.Sel.Name {
			case "Skip", "Skipf", "SkipNow":
				return call{kind: callSkip, name: types.ExprString(sel)}
			case "Run":
				if len(c.Args) == 2 {
					return call{kind: callSubtest, name: types.ExprString(sel)}
				}
			case "Error", "Errorf", "Fail", "FailNow", "Fatal", "Fatalf", "Fuzz":
				return call{kind: callJudge} // f.Fuzz's raw target judges by itself
			}
			return call{}
		}
		// The type of a field or an element is out of the loader's reach, so
		// a method of the right name that takes the test counts.
		pkg, _ := f.qualified(sel, l.framework)
		method := pkg == ""
		switch sel.Sel.Name {
		case "Fuzz":
			if _, ok := l.property(f, sel.X); len(c.Args) == 1 && (ok || method && l.testingParam(f, c.Args[0]) == "F") {
				return l.registration(sel, f, sel.X)
			}
		case "Run":
			if len(c.Args) < 2 {
				break
			}
			_, ok := l.member(f, sel, l.framework.path, "Run")
			if ok || l.config(f, sel.X) || method && l.testingParam(f, c.Args[0]) != "" {
				return l.registration(sel, f, c.Args[1:]...)
			}
		}
	}
	if h := l.function(f, c.Fun); h != nil {
		return call{kind: callHelper, name: h.name, helper: h}
	}
	if l.passesTesting(f, c) {
		return call{kind: callJudge}
	}
	return call{}
}

// registration is a call that registers the properties props, with the
// literals of those the loader can see.
func (l *loader) registration(sel *ast.SelectorExpr, f *File, props ...ast.Expr) call {
	c := call{kind: callProperty, name: types.ExprString(sel)}
	for _, p := range props {
		if lit, _ := l.property(f, p); lit != nil {
			c.props = append(c.props, lit)
		}
	}
	return c
}

func (l *loader) summarize(fn *fn) summary {
	if s, ok := l.memo.summaries[fn.body]; ok {
		return *s
	}
	s := &summary{}
	l.memo.summaries[fn.body] = s
	*s = l.computeSummary(fn)
	return *s
}

func (l *loader) computeSummary(fn *fn) summary {
	var s summary
	f := fn.file
	subtests := map[ast.Node]bool{}
	walk(fn.body, func(n ast.Node, stack []ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		own := !slices.ContainsFunc(stack, func(n ast.Node) bool { return subtests[n] })
		switch c := l.classify(f, ce); c.kind {
		case callSkip:
			if s.skip == "" && !l.replaySkip(f, ce, stack) {
				s.skip, s.skipper = c.name, fn.name
			}
		case callJudge:
			switch {
			case !own || assigned(stack):
			case setupGuard(stack, ce):
				s.guard = true
			default:
				s.judges = true
			}
		case callProperty:
			s.registers, s.guard = true, false
			s.guarded = s.guarded || guarded(stack, ce)
		case callSubtest:
			s.registers, s.guard = true, false
			s.guarded = s.guarded || guarded(stack, ce)
			body := ce.Args[1]
			subtests[body] = true
			if paramOf(body, fn) {
				s.shape = max(s.shape, shapeParameter)
			} else if b := l.function(f, body); b == nil || l.summarize(b).unit() || !l.summarize(b).registers {
				s.shape = shapeOwn
			}
		case callHelper:
			h := l.summarize(c.helper)
			if h.registers {
				s.registers, s.guard = true, false
				s.guarded = s.guarded || h.guarded || guarded(stack, ce)
			}
			if own {
				s.judges = s.judges || h.judges
				s.guard = s.guard || h.guard
			}
			if h.skip != "" && s.skip == "" && l.passesTesting(f, ce) {
				s.skip, s.skipper = h.skip, h.skipper
			}
			switch {
			case h.shape == shapeOwn:
				s.shape = shapeOwn
			case h.shape == shapeParameter && passesParam(ce, fn):
				s.shape = max(s.shape, shapeParameter)
			case h.shape == shapeParameter:
				s.shape = shapeOwn
			}
		}
		return true
	})
	return s
}

func (l *loader) passesTesting(f *File, c *ast.CallExpr) bool {
	for _, arg := range c.Args {
		if l.testingParam(f, arg) != "" {
			return true
		}
	}
	return false
}

func passesParam(c *ast.CallExpr, fn *fn) bool {
	for _, arg := range c.Args {
		if paramOf(arg, fn) {
			return true
		}
	}
	return false
}

// assigned reports whether a call's result is kept, as a fixture's is in
// `logger := zaptest.NewLogger(t)`. An assertion's result is not.
func assigned(stack []ast.Node) bool {
	switch stack[len(stack)-1].(type) {
	case *ast.AssignStmt, *ast.ValueSpec:
		return true
	}
	return false
}

// soleIn is the if statement whose body holds only the call that ends
// stack, without an else, or nil.
func soleIn(stack []ast.Node) *ast.IfStmt {
	n := len(stack)
	if n < 3 {
		return nil
	}
	_, isStmt := stack[n-1].(*ast.ExprStmt)
	block, _ := stack[n-2].(*ast.BlockStmt)
	x, _ := stack[n-3].(*ast.IfStmt)
	if !isStmt || x == nil || x.Body != block || len(block.List) != 1 || x.Else != nil {
		return nil
	}
	return x
}

// setupGuard reports whether a judgment only stops a test whose setup
// failed: t.Fatal or t.Fatalf alone under `if err != nil`. It is setup
// when a registration follows it.
func setupGuard(stack []ast.Node, ce *ast.CallExpr) bool {
	x := soleIn(stack)
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if x == nil || !ok || sel.Sel.Name != "Fatal" && sel.Sel.Name != "Fatalf" {
		return false
	}
	cond, ok := x.Cond.(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ {
		return false
	}
	_, isVar := cond.X.(*ast.Ident)
	null, _ := cond.Y.(*ast.Ident)
	return isVar && null != nil && null.Name == "nil"
}

// replaySkip reports whether a skip is the guard that Fuzz needs under a
// project prefix, `if skip, _ := run.SkipsReplay(); skip { f.Skip() }`,
// which skips only during a replay that Fuzz cannot run. A test needs no
// such guard, since Run selects the replay, and it would skip that replay.
func (l *loader) replaySkip(f *File, skipper *ast.CallExpr, stack []ast.Node) bool {
	x := soleIn(stack)
	by, ok := skipper.Fun.(*ast.SelectorExpr)
	if x == nil || !ok || l.testingParam(f, by.X) == "T" {
		return false
	}
	init, ok := x.Init.(*ast.AssignStmt)
	if !ok || len(init.Lhs) != 2 || len(init.Rhs) != 1 {
		return false
	}
	ce, ok := init.Rhs[0].(*ast.CallExpr)
	if !ok || len(ce.Args) != 0 {
		return false
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	skip, _ := init.Lhs[0].(*ast.Ident)
	cond, _ := x.Cond.(*ast.Ident)
	return ok && sel.Sel.Name == "SkipsReplay" && skip != nil && cond != nil && cond.Name == skip.Name
}

// guarded reports whether n, inside the nodes of stack, runs only under a
// condition: in a branch of an if, switch, or select, or after an earlier
// statement of an enclosing block that can return.
func guarded(stack []ast.Node, n ast.Node) bool {
	child := n
	for i := len(stack) - 1; i >= 0; i-- {
		switch p := stack[i].(type) {
		case *ast.IfStmt:
			if child == p.Body || child == p.Else {
				return true
			}
		case *ast.CaseClause:
			if _, isStmt := child.(ast.Stmt); isStmt {
				return true
			}
		case *ast.CommClause:
			if child != p.Comm {
				return true
			}
		case *ast.BlockStmt:
			for _, s := range p.List {
				if s == child {
					break
				}
				if exits(s) {
					return true
				}
			}
		}
		child = stack[i]
	}
	return false
}

// exits reports whether a statement can leave its function early.
func exits(s ast.Stmt) bool {
	if x, ok := s.(*ast.IfStmt); ok {
		return returns(x.Body) || (x.Else != nil && returns(x.Else))
	}
	return returns(s)
}

// returns reports whether a statement always leaves its function: a
// return, os.Exit, runtime.Goexit, or a block or if that ends in one.
func returns(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.ExprStmt:
		ce, ok := x.X.(*ast.CallExpr)
		return ok && slices.Contains([]string{"os.Exit", "runtime.Goexit"}, types.ExprString(ce.Fun))
	case *ast.BlockStmt:
		return len(x.List) > 0 && returns(x.List[len(x.List)-1])
	case *ast.IfStmt:
		return returns(x.Body) && x.Else != nil && returns(x.Else)
	}
	return false
}

// ambientPackages are the clock, timer, and randomness reads that make a
// function of the history depend on when or where it ran. A package lists
// the members it reads, or the deterministic members it does not.
var ambientPackages = map[string]struct{ only, except []string }{
	"time":         {only: []string{"After", "AfterFunc", "NewTicker", "NewTimer", "Now", "Since", "Sleep", "Tick", "Until"}},
	"math/rand":    {except: []string{"New", "NewSource", "NewZipf", "Rand", "Source", "Source64", "Zipf"}},
	"math/rand/v2": {except: []string{"New", "NewChaCha8", "NewPCG", "NewZipf", "ChaCha8", "PCG", "Rand", "Source", "Zipf"}},
	"crypto/rand":  {},
}

func isAmbient(path, name string) bool {
	pkg, ok := ambientPackages[path]
	if !ok || name == "" {
		return false
	}
	if pkg.only != nil {
		return slices.Contains(pkg.only, name)
	}
	return !slices.Contains(pkg.except, name)
}

// ambientIn finds the first ambient read under root, directly or through
// a function the loader can read. Through names the function that reads.
func (l *loader) ambientIn(f *File, root ast.Node) (ambientRead, bool) {
	var found ambientRead
	ok := false
	walk(root, func(n ast.Node, stack []ast.Node) bool {
		if ok {
			return false
		}
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if p, name := f.qualified(x, l.framework); isAmbient(p, name) {
				found.call, ok = types.ExprString(x), true
				if len(stack) > 0 {
					if ce, isCall := stack[len(stack)-1].(*ast.CallExpr); isCall && ce.Fun == x {
						found.call += "()"
					}
				}
				return false
			}
		case *ast.CallExpr:
			if h := l.function(f, x.Fun); h != nil {
				if r, hit := l.ambientOf(h); hit {
					found, ok = r, true
					return false
				}
			}
		}
		return true
	})
	return found, ok
}

func (l *loader) ambientOf(fn *fn) (ambientRead, bool) {
	if r, ok := l.memo.ambient[fn.body]; ok {
		return *r, r.call != ""
	}
	r := &ambientRead{}
	l.memo.ambient[fn.body] = r
	if found, ok := l.ambientIn(fn.file, fn.body); ok {
		if found.through == "" {
			found.through = fn.name
		}
		*r = found
	}
	return *r, r.call != ""
}
