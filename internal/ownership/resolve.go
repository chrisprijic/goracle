package ownership

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
)

// A callee is a test-file function that a call may run: a declared
// function or method, or a function literal.
type callee struct {
	recv, params *ast.FieldList
	results      *ast.FieldList
	body         *ast.BlockStmt
	info         *types.Info
}

// callees returns the test-file functions that a call may run.
func (r *reader) callees(call source) []callee {
	return r.functions(source{expr: call.expr.(*ast.CallExpr).Fun, info: call.info})
}

// functions returns the test-file functions that a function-valued
// expression may denote: the function or method its name denotes, a
// function literal, or what the variable it names receives.
func (r *reader) functions(src source) []callee {
	fun := ast.Unparen(src.expr)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	var id *ast.Ident
	switch x := fun.(type) {
	case *ast.FuncLit:
		return []callee{literal(x, src.info)}
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return nil
	}
	switch obj := src.info.Uses[id].(type) {
	case *types.Func:
		if x := r.u.byPos[obj.Origin().Pos()]; x != nil {
			if fn, ok := x.decl.(*ast.FuncDecl); ok && fn.Body != nil {
				return []callee{{recv: fn.Recv, params: fn.Type.Params, results: fn.Type.Results, body: fn.Body, info: x.typed.info}}
			}
		}
	case *types.Var:
		if !r.enter(src, 'f') {
			return nil
		}
		defer r.leave(src, 'f')
		var found []callee
		for _, w := range r.vars[obj] {
			if !w.elem && !w.rest {
				found = append(found, r.functions(w)...)
			}
		}
		return found
	}
	return nil
}

func literal(lit *ast.FuncLit, info *types.Info) callee {
	return callee{params: lit.Type.Params, results: lit.Type.Results, body: lit.Body, info: info}
}

// bind records that each parameter of fn receives its argument in call,
// a variadic parameter its trailing arguments, and a method's receiver the
// value it is selected from.
func (r *reader) bind(call source, fn callee) {
	c := call.expr.(*ast.CallExpr)
	if fn.recv != nil && len(fn.recv.List) == 1 && len(fn.recv.List[0].Names) == 1 {
		if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
			if s := call.info.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
				r.param(fn.info, fn.recv.List[0].Names[0], source{expr: sel.X, info: call.info})
			}
		}
	}
	var params []*ast.Ident
	variadic := false
	for _, field := range fn.params.List {
		_, variadic = field.Type.(*ast.Ellipsis)
		if len(field.Names) == 0 {
			params = append(params, nil)
		}
		params = append(params, field.Names...)
	}
	if len(c.Args) == 1 {
		if _, tuple := call.info.TypeOf(c.Args[0]).(*types.Tuple); tuple {
			return // f(g()) passes a tuple, which the reader does not split
		}
	}
	for i, id := range params {
		switch {
		case variadic && i == len(params)-1 && !c.Ellipsis.IsValid():
			r.param(fn.info, id, source{expr: c, info: call.info, rest: true, from: i})
		case i < len(c.Args):
			r.param(fn.info, id, source{expr: c.Args[i], info: call.info})
		}
	}
}

func (r *reader) param(info *types.Info, id *ast.Ident, src source) {
	if id != nil {
		if obj := info.Defs[id]; obj != nil {
			r.vars[obj] = append(r.vars[obj], src)
		}
	}
}

// enter guards a resolution against cycles, such as owns = append(owns, x).
func (r *reader) enter(src source, mode byte) bool {
	v := visit{src, mode}
	if r.busy[v] {
		return false
	}
	r.busy[v] = true
	return true
}

func (r *reader) leave(src source, mode byte) { delete(r.busy, visit{src, mode}) }

// list returns the strings of a string-slice value.
func (r *reader) list(src source) []string {
	if !r.enter(src, 'l') {
		return nil
	}
	defer r.leave(src, 'l')
	if src.rest || src.elem {
		return r.each(r.elements(src), r.str)
	}
	switch x := ast.Unparen(src.expr).(type) {
	case *ast.CompositeLit:
		return r.each(r.elements(src), r.str)
	case *ast.Ident:
		if _, ok := src.info.Uses[x].(*types.Nil); ok || (x.Name == "nil" && src.info.Uses[x] == nil) {
			return nil
		}
		return r.each(r.writes(x, src), r.list)
	case *ast.SelectorExpr:
		return r.each(r.writes(x, src), r.list)
	case *ast.IndexExpr:
		return r.each(r.elements(source{expr: x.X, info: src.info}), r.list)
	case *ast.CallExpr:
		return r.result(x, src)
	}
	r.fail(src.expr, "%s is not a list literal, variable, field, or call that the analysis reads", types.ExprString(src.expr))
	return nil
}

// result reads a call's string-slice value: append, slices.Concat,
// slices.Clone, a conversion, or a test-file function's returned values.
func (r *reader) result(call *ast.CallExpr, src source) []string {
	arg := func(i int) source { return source{expr: call.Args[i], info: src.info} }
	tv := src.info.Types[call.Fun]
	switch name := calleeName(src.info, call.Fun); {
	case name == "append" && tv.IsBuiltin() && len(call.Args) > 0:
		out := r.list(arg(0))
		if call.Ellipsis.IsValid() && len(call.Args) == 2 {
			return append(out, r.list(arg(1))...)
		}
		for i := range call.Args[1:] {
			out = append(out, r.str(arg(i+1))...)
		}
		return out
	case name == "slices.Concat" && call.Ellipsis.IsValid() && len(call.Args) == 1:
		return r.each(r.elements(arg(0)), r.list)
	case name == "slices.Concat", name == "slices.Clone", tv.IsType() && len(call.Args) == 1:
		return r.each(r.argSources(call, src.info), r.list)
	}
	fns := r.callees(src)
	if len(fns) == 0 {
		r.fail(call, "%s calls a function outside the package's test files", types.ExprString(call))
	}
	var out []string
	for _, fn := range fns {
		for _, v := range returned(fn) {
			out = append(out, r.list(source{expr: v, info: fn.info})...)
		}
	}
	return out
}

func (r *reader) argSources(call *ast.CallExpr, info *types.Info) []source {
	out := make([]source, len(call.Args))
	for i, a := range call.Args {
		out[i] = source{expr: a, info: info}
	}
	return out
}

func calleeName(info *types.Info, fun ast.Expr) string {
	switch x := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		if fn, ok := info.Uses[x.Sel].(*types.Func); ok && fn.Pkg() != nil {
			return fn.Pkg().Path() + "." + fn.Name()
		}
	}
	return ""
}

// returned lists the first result of each return statement of fn, outside
// the function literals it holds; a bare return returns its named result.
func returned(fn callee) []ast.Expr {
	var out []ast.Expr
	ast.Inspect(fn.body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(n.Results) > 0 {
				out = append(out, n.Results[0])
			} else if fn.results != nil && len(fn.results.List) > 0 && len(fn.results.List[0].Names) > 0 {
				out = append(out, fn.results.List[0].Names[0])
			}
		}
		return true
	})
	return out
}

// str returns the strings a string-valued expression may hold.
func (r *reader) str(src source) []string {
	if !r.enter(src, 's') {
		return nil
	}
	defer r.leave(src, 's')
	if src.elem {
		return r.each(r.elements(source{expr: src.expr, info: src.info}), r.str)
	}
	if !src.rest {
		if tv := src.info.Types[src.expr]; tv.Value != nil && tv.Value.Kind() == constant.String {
			return []string{constant.StringVal(tv.Value)}
		}
		switch x := ast.Unparen(src.expr).(type) {
		case *ast.BasicLit:
			if s, err := strconv.Unquote(x.Value); err == nil && x.Kind == token.STRING {
				return []string{s}
			}
		case *ast.Ident:
			return r.each(r.writes(x, src), r.str)
		case *ast.SelectorExpr:
			return r.each(r.writes(x, src), r.str)
		}
	}
	r.fail(src.expr, "%s is not a constant string", types.ExprString(src.expr))
	return nil
}

// elements returns the element values of a slice, array, or map value.
func (r *reader) elements(src source) []source {
	if src.rest {
		var out []source
		for _, a := range src.expr.(*ast.CallExpr).Args[src.from:] {
			out = append(out, source{expr: a, info: src.info})
		}
		return out
	}
	if src.elem {
		var out []source
		for _, e := range r.elements(source{expr: src.expr, info: src.info}) {
			out = append(out, r.elements(e)...)
		}
		return out
	}
	switch x := ast.Unparen(src.expr).(type) {
	case *ast.CompositeLit:
		var out []source
		for _, elt := range x.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				elt = kv.Value
			}
			out = append(out, source{expr: elt, info: src.info})
		}
		return out
	case *ast.Ident, *ast.SelectorExpr:
		var out []source
		for _, w := range r.writes(x, src) {
			if r.enter(w, 'e') {
				out = append(out, r.elements(w)...)
				r.leave(w, 'e')
			}
		}
		return out
	}
	r.fail(src.expr, "%s is not a literal, variable, or field whose elements the analysis reads", types.ExprString(src.expr))
	return nil
}

// writes returns what the tree assigns to the variable or field that an
// identifier or selector reads.
func (r *reader) writes(x ast.Expr, src source) []source {
	var obj types.Object
	switch x := x.(type) {
	case *ast.Ident:
		obj = object(src.info, x)
	case *ast.SelectorExpr:
		if sel := src.info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal || sel == nil && src.info.Uses[x.Sel] == nil && !isPackage(src.info, x.X) {
			if w := r.fields[x.Sel.Name]; len(w) > 0 {
				return w
			}
			r.fail(x, "nothing that %s reaches writes field %s", r.test, x.Sel.Name)
			return nil
		}
		obj = src.info.Uses[x.Sel]
	}
	if w := r.vars[obj]; len(w) > 0 {
		return w
	}
	r.fail(x, "nothing that %s reaches assigns or passes %s", r.test, types.ExprString(x))
	return nil
}

func (r *reader) each(sources []source, read func(source) []string) []string {
	var out []string
	for _, s := range sources {
		out = append(out, read(s)...)
	}
	return out
}

func (r *reader) fail(at ast.Node, format string, args ...any) {
	r.problems = append(r.problems, Problem{Test: r.test, Position: position(r.fset.Position(at.Pos())), Reason: fmt.Sprintf(format, args...)})
}
