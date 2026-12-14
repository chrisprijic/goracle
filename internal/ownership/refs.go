package ownership

import (
	"go/ast"
	"go/token"
	"go/types"
)

// references returns the units that x's text refers to, in first-seen
// order:
//
//   - every package function, method, variable, or constant that an
//     identifier in the text uses, whether called, read, written, or passed
//     as a value, through generic instantiation, embedding, and aliases;
//   - for a call or method value through an interface or a type parameter,
//     the matching method of every package type that implements it;
//   - for a value of a package type that the text converts to an interface,
//     explicitly or by assignment, argument, return, element, or send, every
//     method of that type's method set, since code outside the package may
//     call any of them.
func (u *universe) references(x *unit) []*unit {
	if x.text == nil {
		return nil
	}
	info := x.typed.info
	var found []*unit
	seen := map[*unit]bool{}
	add := func(y *unit) {
		if y != nil && !seen[y] {
			seen[y] = true
			found = append(found, y)
		}
	}
	escape := func(target types.Type, value ast.Expr) {
		if target == nil || !types.IsInterface(target) {
			return
		}
		t := info.TypeOf(value)
		if t == nil || types.IsInterface(t) {
			return
		}
		if _, tuple := t.(*types.Tuple); tuple {
			return
		}
		methods := types.NewMethodSet(t)
		for i := range methods.Len() {
			add(u.method(methods.At(i).Obj()))
		}
	}
	var results []*types.Tuple // the enclosing functions' results, innermost last
	if fn, ok := x.obj.(*types.Func); ok {
		results = append(results, fn.Type().(*types.Signature).Results())
	}
	if s, ok := x.decl.(*ast.ValueSpec); ok && s.Type != nil {
		if value, ok := x.text.(ast.Expr); ok {
			escape(info.TypeOf(s.Type), value)
		}
	}
	var stack []ast.Node
	ast.Inspect(x.text, func(n ast.Node) bool {
		if n == nil {
			if _, ok := stack[len(stack)-1].(*ast.FuncLit); ok {
				results = results[:len(results)-1]
			}
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *ast.FuncLit:
			var res *types.Tuple
			if sig, ok := info.TypeOf(n).(*types.Signature); ok {
				res = sig.Results()
			}
			results = append(results, res)
		case *ast.Ident:
			u.uses(info.Uses[n], add)
		case *ast.CallExpr:
			arguments(info, n, escape)
		case *ast.AssignStmt:
			if n.Tok == token.ASSIGN && len(n.Lhs) == len(n.Rhs) {
				for i, lhs := range n.Lhs {
					escape(info.TypeOf(lhs), n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				for _, value := range n.Values {
					escape(info.TypeOf(n.Type), value)
				}
			}
		case *ast.ReturnStmt:
			if len(results) == 0 {
				break
			}
			if res := results[len(results)-1]; res != nil && res.Len() == len(n.Results) {
				for i, value := range n.Results {
					escape(res.At(i).Type(), value)
				}
			}
		case *ast.CompositeLit:
			elements(info, n, escape)
		case *ast.SendStmt:
			if ch, ok := under(info.TypeOf(n.Chan)).(*types.Chan); ok {
				escape(ch.Elem(), n.Value)
			}
		}
		return true
	})
	return found
}

// uses adds the units that a used object denotes.
func (u *universe) uses(obj types.Object, add func(*unit)) {
	switch obj := obj.(type) {
	case *types.Func:
		obj = obj.Origin()
		if x := u.byPos[obj.Pos()]; x != nil {
			add(x)
			return
		}
		if recv := obj.Type().(*types.Signature).Recv(); recv != nil {
			if iface, ok := recv.Type().Underlying().(*types.Interface); ok {
				u.dispatch(iface, obj, add)
			}
		}
	case *types.Var, *types.Const:
		add(u.byPos[obj.Pos()])
	}
}

// dispatch adds the method named like m of every package type that
// implements iface. A generic type is a candidate whenever its method set
// has the name, since its instances are not enumerable.
func (u *universe) dispatch(iface *types.Interface, m *types.Func, add func(*unit)) {
	for _, n := range u.named {
		if types.IsInterface(n) {
			continue
		}
		ptr := types.NewPointer(n)
		if n.TypeParams().Len() == 0 {
			if missing, _ := types.MissingMethod(ptr, iface, true); missing != nil {
				continue
			}
		}
		if sel := types.NewMethodSet(ptr).Lookup(m.Pkg(), m.Name()); sel != nil {
			add(u.method(sel.Obj()))
		}
	}
}

// method returns the unit that declares a method object, if any.
func (u *universe) method(obj types.Object) *unit {
	if fn, ok := obj.(*types.Func); ok {
		return u.byPos[fn.Origin().Pos()]
	}
	return nil
}

// arguments reports each argument of a call or conversion with the type it
// is assigned to.
func arguments(info *types.Info, call *ast.CallExpr, assign func(types.Type, ast.Expr)) {
	tv := info.Types[call.Fun]
	switch {
	case tv.IsType():
		if len(call.Args) == 1 {
			assign(tv.Type, call.Args[0])
		}
	case tv.IsBuiltin():
		if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && id.Name == "append" && len(call.Args) > 1 && !call.Ellipsis.IsValid() {
			if s, ok := under(info.TypeOf(call.Args[0])).(*types.Slice); ok {
				for _, arg := range call.Args[1:] {
					assign(s.Elem(), arg)
				}
			}
		}
	default:
		sig, ok := under(tv.Type).(*types.Signature)
		if !ok {
			return
		}
		params := sig.Params()
		for i, arg := range call.Args {
			switch last := params.Len() - 1; {
			case sig.Variadic() && i >= last && !call.Ellipsis.IsValid():
				if s, ok := params.At(last).Type().(*types.Slice); ok {
					assign(s.Elem(), arg)
				}
			case i < params.Len():
				assign(params.At(i).Type(), arg)
			}
		}
	}
}

// elements reports each element of a composite literal with the type it is
// assigned to.
func elements(info *types.Info, lit *ast.CompositeLit, assign func(types.Type, ast.Expr)) {
	t := under(info.TypeOf(lit))
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem().Underlying()
	}
	for i, elt := range lit.Elts {
		key, value := ast.Expr(nil), elt
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			key, value = kv.Key, kv.Value
		}
		switch t := t.(type) {
		case *types.Struct:
			if id, ok := key.(*ast.Ident); ok {
				for j := range t.NumFields() {
					if f := t.Field(j); f.Name() == id.Name {
						assign(f.Type(), value)
					}
				}
			} else if key == nil && i < t.NumFields() {
				assign(t.Field(i).Type(), value)
			}
		case *types.Slice:
			assign(t.Elem(), value)
		case *types.Array:
			assign(t.Elem(), value)
		case *types.Map:
			if key != nil {
				assign(t.Key(), key)
			}
			assign(t.Elem(), value)
		}
	}
}

func under(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return t.Underlying()
}
