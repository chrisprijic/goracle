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
type summary struct {
	clean     bool
	registers bool
	guarded   bool
	shape     shape
	skip      string
	skipper   string
}

type ambientRead struct{ call, through string }

// memo holds one answer per function body for a lint run. A body under
// computation answers zero, so recursion ends.
type memo struct {
	summaries map[*ast.BlockStmt]*summary
	ambient   map[*ast.BlockStmt]*ambientRead
}

func newMemo() memo {
	return memo{summaries: make(map[*ast.BlockStmt]*summary), ambient: make(map[*ast.BlockStmt]*ambientRead)}
}

type callKind uint8

const (
	callOther    callKind = iota
	callSkip              // t.Skip, t.Skipf, t.SkipNow
	callProperty          // Run(t, p...) or p.Fuzz(f) on goracle.Property values
	callSubtest           // t.Run(name, body)
	callSetup             // t.Parallel(), t.Helper()
	callHelper            // a function the loader can read
)

type call struct {
	kind   callKind
	name   string
	props  []property
	helper *fn
}

// classify says what a call does to a test, as every rule reads it.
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
			case "Parallel", "Helper":
				return call{kind: callSetup}
			}
			return call{}
		}
		if sel.Sel.Name == "Fuzz" && len(c.Args) == 1 {
			if p, ok := l.property(f, sel.X); ok {
				return call{kind: callProperty, name: types.ExprString(sel), props: []property{p}}
			}
		}
		// goracle.Run and Config.Run register each property after the test.
		if sel.Sel.Name == "Run" && len(c.Args) > 1 && l.testingParam(f, c.Args[0]) != "" {
			var props []property
			for _, arg := range c.Args[1:] {
				p, ok := l.property(f, arg)
				if !ok {
					return call{}
				}
				props = append(props, p)
			}
			return call{kind: callProperty, name: types.ExprString(sel), props: props}
		}
	}
	if h := l.function(f, c.Fun); h != nil {
		return call{kind: callHelper, name: h.name, helper: h}
	}
	return call{}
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
	walk(fn.body, func(n ast.Node, stack []ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch c := l.classify(f, ce); c.kind {
		case callSkip:
			if s.skip == "" {
				s.skip, s.skipper = c.name, fn.name
			}
		case callProperty:
			s.registers = true
			s.guarded = s.guarded || guarded(stack, ce)
		case callSubtest:
			s.registers = true
			s.guarded = s.guarded || guarded(stack, ce)
			body := ce.Args[1]
			if paramOf(body, fn) {
				s.shape = max(s.shape, shapeParameter)
			} else if b := l.function(f, body); b == nil || !l.summarize(b).clean {
				s.shape = shapeOwn
			}
		case callHelper:
			h := l.summarize(c.helper)
			if h.registers {
				s.registers = true
				s.guarded = s.guarded || h.guarded || guarded(stack, ce)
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
	s.clean = l.cleanBody(f, fn.body)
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

// cleanBody reports whether every statement registers a property, a
// subtest whose body is clean, or a clean helper, declares a property,
// sets the test up with Parallel or Helper, or skips it, or is control flow
// around such statements. Skips and conditions are no-disabled's to judge.
func (l *loader) cleanBody(f *File, body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		if !l.cleanStmt(f, stmt) {
			return false
		}
	}
	return true
}

func (l *loader) cleanStmt(f *File, stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.EmptyStmt, *ast.BranchStmt:
		return true
	case *ast.ReturnStmt:
		return len(s.Results) == 0
	case *ast.BlockStmt:
		return l.cleanBody(f, s)
	case *ast.IfStmt:
		return (s.Init == nil || l.cleanStmt(f, s.Init)) && l.cleanBody(f, s.Body) && (s.Else == nil || l.cleanStmt(f, s.Else))
	case *ast.ForStmt:
		return l.cleanBody(f, s.Body)
	case *ast.RangeStmt:
		return l.cleanBody(f, s.Body)
	case *ast.SwitchStmt:
		return l.cleanClauses(f, s.Body)
	case *ast.TypeSwitchStmt:
		return l.cleanClauses(f, s.Body)
	case *ast.ExprStmt:
		ce, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		switch c := l.classify(f, ce); c.kind {
		case callProperty, callSetup, callSkip:
			return true
		case callSubtest:
			b := l.function(f, ce.Args[1])
			return b != nil && l.summarize(b).clean
		case callHelper:
			return l.summarize(c.helper).clean
		}
	case *ast.AssignStmt:
		return s.Tok == token.DEFINE && l.allProperties(f, s.Rhs)
	case *ast.DeclStmt:
		g, ok := s.Decl.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			return false
		}
		for _, spec := range g.Specs {
			vs := spec.(*ast.ValueSpec)
			if len(vs.Values) == 0 || !l.allProperties(f, vs.Values) {
				return false
			}
		}
		return true
	}
	return false
}

func (l *loader) cleanClauses(f *File, body *ast.BlockStmt) bool {
	for _, clause := range body.List {
		for _, stmt := range clause.(*ast.CaseClause).Body {
			if !l.cleanStmt(f, stmt) {
				return false
			}
		}
	}
	return true
}

func (l *loader) allProperties(f *File, values []ast.Expr) bool {
	for _, v := range values {
		if _, ok := l.property(f, v); !ok {
			return false
		}
	}
	return true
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
