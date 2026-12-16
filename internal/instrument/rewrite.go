package instrument

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// number is site's constraint of the types that + and - both apply to.
var number = func() *types.Interface {
	var terms []*types.Term
	for k := types.Int; k <= types.Complex128; k++ {
		terms = append(terms, types.NewTerm(true, types.Typ[k]))
	}
	return types.NewInterfaceType(nil, []types.Type{types.NewUnion(terms)}).Complete()
}()

// numeric reports whether + and - both apply to t: a numeric type, or a type
// parameter whose every type is one.
func numeric(t types.Type) bool {
	if p, ok := t.(*types.TypeParam); ok {
		return types.Satisfies(p, number)
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsNumeric != 0
}

var swap = map[string]string{"==": "!=", "!=": "==", "<": "<=", "<=": "<", ">": ">=", ">=": ">", "&&": "||", "||": "&&", "+": "-", "-": "+", "+=": "-=", "-=": "+=", "++": "--", "--": "++", "true": "false", "false": "true"}

// untyped reports whether e takes its type from its context, as a constant or
// a shift of one does. A typed constant counts too.
func (f *file) untyped(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.BinaryExpr:
		if x.Op == token.SHL || x.Op == token.SHR {
			return f.untyped(x.X)
		}
		return f.untyped(x.X) && f.untyped(x.Y)
	case *ast.UnaryExpr:
		return f.untyped(x.X)
	}
	return f.Info.Types[e].Value != nil
}

func (f *file) binary(x *ast.BinaryExpr) {
	op := x.Op.String()
	to, ok := swap[op]
	if !ok || f.Info.Types[x].Value != nil {
		return
	}
	t := f.Info.TypeOf(x)
	// A rewrite names the result type. Inference would give an untyped
	// operand such as 1<<n its default type instead of the one the context set.
	typ := f.typeName(t, x.Pos())
	if op == "+" || op == "-" {
		if !numeric(t) {
			return
		}
		// A type with no name here is left to inference, which needs an
		// operand that carries it.
		if typ == "" && f.untyped(x.X) && f.untyped(x.Y) {
			return
		}
		if typ != "" {
			typ = "[" + typ + "]"
		}
		id := f.add(x, x.OpPos, "arithmetic-swap", op, to)
		f.replace(x, fmt.Sprintf("%s.Arithmetic%s(%s,%t,%s,%s)", f.alias, typ, id, op == "+", f.code(x.X), f.code(x.Y)))
		return
	}
	if typ == "" {
		return
	}
	if (op == "&&" || op == "||") && f.recovers(x.Y) {
		return
	}
	left, right := f.code(x.X), f.code(x.Y)
	id := f.add(x, x.OpPos, "binary-swap", op, to)
	m := &f.sites[len(f.sites)-1]
	var expr string
	switch op {
	case "==", "!=":
		expr = fmt.Sprintf("%s.Flip(%s,%s)", f.alias, id, f.code(x))
	case "&&", "||":
		if a, ok := x.X.(*ast.Ident); ok {
			if b, ok := x.Y.(*ast.Ident); ok && a.Name == b.Name {
				m.Evidence = "dead code"
			}
		}
		expr = fmt.Sprintf("%s.Logic[%s](%s,%t,%s,func()%s{return %s})", f.alias, typ, id, op == "&&", left, typ, right)
	default:
		expr = fmt.Sprintf("%s.Order(%s,%q,%s,%s)", f.alias, id, op, left, right)
		m.Outside = f.outside(x.X, x.Y)
		if m.Outside == "" {
			m.Outside = f.outside(x.Y, x.X)
		}
		if f.original(x.X) == f.original(x.Y) && (op == "<" || op == ">") {
			m.Evidence = "boundary: tie"
		}
		for _, side := range []ast.Expr{x.X, x.Y} {
			if v := f.Info.Types[side].Value; v != nil && v.Kind() == constant.Float && constant.Sign(v) == 0 {
				m.Evidence = "boundary: -0"
			}
		}
	}
	if op != "&&" && op != "||" && typ != "bool" {
		expr = typ + "(" + expr + ")"
	}
	f.replace(x, expr)
}

func (f *file) rewriteAfterChildren(node, parent ast.Node) {
	a := f.alias
	switch x := node.(type) {
	case *ast.BlockStmt:
		switch parent.(type) {
		case nil, *ast.FuncLit, *ast.ForStmt, *ast.RangeStmt:
			opaque := f.opaque(x)
			body := f.code(x)
			f.replace(x, fmt.Sprintf("{%s.Tick(%t);%s", a, opaque, body[1:]))
		}
	case *ast.BinaryExpr:
		f.binary(x)
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			id := f.add(x, x.OpPos, "drop-not", "!", "")
			f.replace(x, fmt.Sprintf("%s.Flip(%s,%s)", a, id, f.code(x)))
		}
	case *ast.Ident:
		if x.Name != "true" && x.Name != "false" || f.Info.Uses[x] != types.Universe.Lookup(x.Name) {
			return
		}
		if kv, ok := parent.(*ast.KeyValueExpr); ok && kv.Key == x {
			return
		}
		typ := f.typeName(f.Info.TypeOf(x), x.Pos())
		if typ == "" {
			return
		}
		id := f.add(x, x.Pos(), "bool-flip", x.Name, swap[x.Name])
		f.replace(x, fmt.Sprintf("%s.Flip[%s](%s,%s)", a, typ, id, x.Name))
	case *ast.IfStmt:
		c := x.Cond
		yes := f.add(c, c.Pos(), "if-true", f.original(c), "true")
		no := f.add(c, c.Pos(), "if-false", f.original(c), "false")
		f.replace(c, fmt.Sprintf("%s.Branch(%s,%s,%s)", a, yes, no, f.code(c)))
		// When both branches return the same thing, no change to the
		// condition can show: not a forced outcome, which still evaluates
		// the condition, nor a site of a condition that calls nothing
		// (schemata.mjs lines 726 to 748 and 1144 to 1162). A name the
		// initializer declares can mean another variable in each branch,
		// so such an if is left alone.
		if x.Init != nil {
			return
		}
		var otherwise ast.Stmt = x.Else
		var list []ast.Stmt
		switch p := parent.(type) {
		case *ast.BlockStmt:
			list = p.List
		case *ast.CaseClause:
			list = p.Body
		case *ast.CommClause:
			list = p.Body
		}
		if i := slices.Index(list, ast.Stmt(x)); otherwise == nil && i >= 0 && i+1 < len(list) {
			otherwise = list[i+1]
		}
		if then := f.returned(x.Body); then == "" || then != f.returned(otherwise) {
			return
		}
		lo, hi := f.offsets.PositionFor(c.Pos(), false), f.offsets.PositionFor(c.End(), false)
		for i, m := range f.sites {
			from := m.Line > lo.Line || m.Line == lo.Line && m.Column >= lo.Column
			to := m.Line < hi.Line || m.Line == hi.Line && m.Column < hi.Column
			if m.ID == yes || m.ID == no || from && to && pure(c) {
				f.sites[i].Evidence = "dead code"
			}
		}
	case *ast.ForStmt:
		if c := x.Cond; c != nil {
			id := f.add(c, c.Pos(), "loop-false", f.original(c), "false")
			f.replace(c, fmt.Sprintf("!%s.Active(%s) && (%s)", a, id, f.code(c)))
		}
	case *ast.IncDecStmt:
		if !f.Info.Types[x.X].Addressable() {
			return
		}
		op := x.Tok.String()
		id := f.add(x, x.TokPos, "arithmetic-swap", op, swap[op])
		f.replace(x, fmt.Sprintf("%s.Step(%s,%t,&(%s))", a, id, x.Tok == token.INC, f.code(x.X)))
	case *ast.AssignStmt:
		if x.Tok != token.ADD_ASSIGN && x.Tok != token.SUB_ASSIGN {
			return
		}
		if !inList(parent) {
			return
		}
		if !numeric(f.Info.TypeOf(x.Lhs[0])) {
			return
		}
		op := x.Tok.String()
		id := f.add(x, x.TokPos, "arithmetic-swap", op, swap[op])
		f.replace(x, fmt.Sprintf("if %s.Infect(%s){%s %s %s}else{%s}", a, id, f.original(x.Lhs[0]), swap[op], f.original(x.Rhs[0]), f.code(x)))
	case *ast.CallExpr:
		f.call(x, parent)
	case *ast.KeyValueExpr:
		lit, ok := parent.(*ast.CompositeLit)
		if !ok {
			return
		}
		if _, ok := f.Info.TypeOf(lit).Underlying().(*types.Struct); !ok {
			return
		}
		if nested, ok := x.Value.(*ast.CompositeLit); ok && nested.Type == nil {
			return
		}
		f.lazy(x.Value, x.Key.Pos(), "field-drop", f.Info.TypeOf(x.Key))
	case *ast.ReturnStmt:
		for _, e := range x.Results {
			typ := f.typeName(f.Info.TypeOf(e), e.Pos())
			if typ == "" || f.zero(e) {
				continue
			}
			id := f.add(e, e.Pos(), "return-zero", f.original(e), "zero")
			f.replace(e, fmt.Sprintf("%s.Return[%s](%s,%s)", a, typ, id, f.code(e)))
		}
	}
}

func inList(n ast.Node) bool {
	switch n.(type) {
	case *ast.BlockStmt, *ast.CaseClause, *ast.CommClause:
		return true
	}
	return false
}

// recovers reports whether e calls recover itself. Only the deferred
// function can, so e must not move into a function literal.
func (f *file) recovers(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.Ident:
			found = found || f.Info.Uses[x] == types.Universe.Lookup("recover")
		}
		return !found
	})
	return found
}

func (f *file) lazy(e ast.Expr, pos token.Pos, op string, t types.Type) {
	typ := f.typeName(t, e.Pos())
	if typ == "" || f.recovers(e) {
		return
	}
	id := f.add(e, pos, op, f.original(e), "zero")
	f.replace(e, fmt.Sprintf("%s.Value(%s,func() %s{return %s})", f.alias, id, typ, f.code(e)))
}

func (f *file) call(x *ast.CallExpr, parent ast.Node) {
	if f.Info.Types[x.Fun].IsType() || f.Info.Types[x].Value != nil {
		return
	}
	if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "recover" || id.Name == "panic") {
		return
	}
	switch p := parent.(type) {
	case *ast.ExprStmt:
		if len(f.stack) < 3 || !inList(f.stack[len(f.stack)-3]) {
			return
		}
		id := f.add(x, x.Pos(), "delete-call", f.original(x), "skip")
		f.replace(x, fmt.Sprintf("if !%s.Active(%s){%s}", f.alias, id, f.code(x)))
		return
	case *ast.GoStmt, *ast.DeferStmt, *ast.IndexExpr, *ast.SelectorExpr, *ast.SliceExpr:
		return
	case *ast.CallExpr:
		if p.Fun == x {
			return
		}
	}
	f.lazy(x, x.Pos(), "value-zero", f.Info.TypeOf(x))
}

func (f *file) opaque(block *ast.BlockStmt) bool {
	opaque := false
	ast.Inspect(block, func(n ast.Node) bool {
		if opaque {
			return false
		}
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.GoStmt:
			opaque = true
		case *ast.Ident:
			if pkg, ok := f.Info.Uses[x].(*types.PkgName); ok {
				path := pkg.Imported().Path()
				switch strings.Split(path, "/")[0] {
				case "time", "os", "net", "syscall", "unsafe", "runtime", "crypto":
					opaque = true
				}
			}
		}
		return true
	})
	return opaque
}

func (f *file) zero(e ast.Expr) bool {
	if f.original(e) == "nil" {
		return true
	}
	v := f.Info.Types[e].Value
	if v == nil {
		return false
	}
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	case constant.Float, constant.Int:
		return constant.Sign(v) == 0
	}
	return false
}

func (f *file) outside(operand, bound ast.Expr) string {
	cast, ok := operand.(*ast.CallExpr)
	if !ok || len(cast.Args) != 1 || !f.Info.Types[cast.Fun].IsType() {
		return ""
	}
	to, ok := f.Info.TypeOf(cast).Underlying().(*types.Basic)
	if !ok || to.Info()&types.IsFloat == 0 {
		return ""
	}
	from, ok := f.Info.TypeOf(cast.Args[0]).Underlying().(*types.Basic)
	if !ok || from.Info()&types.IsInteger == 0 {
		return ""
	}
	v := f.Info.Types[bound].Value
	if v == nil {
		return ""
	}
	n, exact := constant.Float64Val(v)
	if !exact || float64(int64(n)) == n || n > 1<<52 || n < -(1<<52) {
		return ""
	}
	if to.Kind() == types.Float32 && float64(float32(n)) != n {
		return ""
	}
	return fmt.Sprintf("tie at %g requires a fractional %s", n, from)
}

// returned is the source of the return statement that s is, alone or in a
// block, and "" for any other statement.
func (f *file) returned(s ast.Stmt) string {
	if b, ok := s.(*ast.BlockStmt); ok && len(b.List) == 1 {
		s = b.List[0]
	}
	if r, ok := s.(*ast.ReturnStmt); ok {
		return f.original(r)
	}
	return ""
}

// pure reports whether e reads only names and constants, through
// comparisons, logical operators and !, so it calls nothing.
func pure(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident, *ast.BasicLit:
		return true
	case *ast.UnaryExpr:
		return x.Op == token.NOT && pure(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
			return pure(x.X) && pure(x.Y)
		}
	}
	return false
}
