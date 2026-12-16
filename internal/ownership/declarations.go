package ownership

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// declare reads the files and the Owns declarations of each top-level Test
// function in the test universe u.
//
// A test declares what its static reference tree in the test files writes
// to a struct field named Owns of a string-slice type, in a composite
// literal or an assignment, as goracle.Property and any wrapper's options
// struct do. Values are read flow-insensitively over that tree: a variable
// or parameter holds every value the tree assigns or passes to it, and a
// field read holds every value the tree writes to a field of that name.
func declare(fset *token.FileSet, u *universe) (tests, declared map[string][]string, problems []Problem) {
	tests, declared = map[string][]string{}, map[string][]string{}
	seen := map[Problem]bool{}
	for _, x := range u.units {
		if !isTest(x) {
			continue
		}
		tests[x.name] = append(tests[x.name], x.file)
		r := &reader{fset: fset, u: u, test: x.name, vars: map[types.Object][]source{}, fields: map[string][]source{}, busy: map[visit]bool{}}
		r.collect(x)
		if len(r.owns) == 0 {
			continue
		}
		entries := declared[x.name]
		for _, site := range r.owns {
			entries = append(entries, r.list(site)...)
		}
		slices.Sort(entries)
		declared[x.name] = slices.Compact(entries)
		for _, p := range r.problems {
			if !seen[p] {
				seen[p] = true
				problems = append(problems, p)
			}
		}
	}
	return tests, declared, problems
}

// isTest reports whether x is a function that `go test` runs as a top-level
// test: TestXxx with one *testing.T parameter, read from syntax so that a
// test file that does not type-check still has its tests.
func isTest(x *unit) bool {
	fn, ok := x.decl.(*ast.FuncDecl)
	if !ok || fn.Recv != nil || fn.Type.TypeParams != nil || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) > 1 {
		return false
	}
	rest, ok := strings.CutPrefix(fn.Name.Name, "Test")
	if r, _ := utf8.DecodeRuneInString(rest); !ok || unicode.IsLower(r) {
		return false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	switch t := star.X.(type) {
	case *ast.SelectorExpr:
		return t.Sel.Name == "T"
	case *ast.Ident: // testing.T through a dot import
		return t.Name == "T"
	}
	return false
}

// A source is one value that a variable, parameter, or field receives.
type source struct {
	expr ast.Expr // the value; for rest, the call that passes it
	info *types.Info
	elem bool // an element of expr's value, as a range variable receives
	rest bool // the arguments of the call expr from index from on, as a variadic parameter receives
	from int
}

// visit is a source under resolution as a list ('l'), a string ('s'),
// elements ('e'), or functions ('f').
type visit struct {
	source
	mode byte
}

// reader collects the writes of one test's reference tree and resolves
// Owns values through them.
type reader struct {
	fset     *token.FileSet
	u        *universe
	test     string
	vars     map[types.Object][]source
	fields   map[string][]source
	owns     []source
	calls    []source // every call in the tree, bound to its callees once writes are known
	busy     map[visit]bool
	problems []Problem
}

func (r *reader) collect(test *unit) {
	seen := map[*unit]bool{}
	var walk func(*unit)
	walk = func(x *unit) {
		if seen[x] {
			return
		}
		seen[x] = true
		r.scan(x)
		for _, next := range x.edges {
			walk(next)
		}
	}
	walk(test)
	// A binding can give a function-valued variable its callees, which
	// bind further calls, so binding repeats until nothing new binds.
	bound := map[[2]ast.Node]bool{}
	for grew := true; grew; {
		grew = false
		for _, call := range r.calls {
			for _, fn := range r.callees(call) {
				if key := [2]ast.Node{call.expr, fn.body}; !bound[key] {
					bound[key], grew = true, true
					r.bind(call, fn)
				}
			}
		}
	}
}

// scan records the writes in one unit's text.
func (r *reader) scan(x *unit) {
	info := x.typed.info
	if s, ok := x.decl.(*ast.ValueSpec); ok && len(s.Values) == len(s.Names) && x.obj != nil {
		r.vars[x.obj] = append(r.vars[x.obj], source{expr: x.text.(ast.Expr), info: info})
	}
	if x.text == nil {
		return
	}
	ast.Inspect(x.text, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if (n.Tok == token.ASSIGN || n.Tok == token.DEFINE) && len(n.Lhs) == len(n.Rhs) {
				for i, lhs := range n.Lhs {
					r.assign(lhs, source{expr: n.Rhs[i], info: info})
				}
			}
		case *ast.ValueSpec:
			if len(n.Values) == len(n.Names) {
				for i, id := range n.Names {
					r.assign(id, source{expr: n.Values[i], info: info})
				}
			}
		case *ast.RangeStmt:
			if n.Value != nil {
				r.assign(n.Value, source{expr: n.X, info: info, elem: true})
			}
		case *ast.CompositeLit:
			r.literal(n, info)
		case *ast.CallExpr:
			r.calls = append(r.calls, source{expr: n, info: info})
		}
		return true
	})
}

// assign records that lhs receives src.
func (r *reader) assign(lhs ast.Expr, src source) {
	switch x := ast.Unparen(lhs).(type) {
	case *ast.Ident:
		if obj := object(src.info, x); obj != nil {
			r.vars[obj] = append(r.vars[obj], src)
		}
	case *ast.IndexExpr:
		// The list that x.X holds then holds src too.
		r.assign(x.X, source{expr: &ast.CompositeLit{Elts: []ast.Expr{src.expr}}, info: src.info})
	case *ast.SelectorExpr:
		if sel := src.info.Selections[x]; sel != nil && sel.Kind() == types.FieldVal {
			r.field(x.Sel.Name, sel.Obj().Type(), src)
		} else if obj := src.info.Uses[x.Sel]; obj != nil {
			r.vars[obj] = append(r.vars[obj], src)
		} else if !isPackage(src.info, x.X) {
			r.field(x.Sel.Name, nil, src)
		}
	}
}

// literal records the field writes of a struct literal. A literal whose
// type is unknown, in a test that does not type-check, writes each
// identifier key as a field.
func (r *reader) literal(lit *ast.CompositeLit, info *types.Info) {
	t := under(info.TypeOf(lit))
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem().Underlying()
	}
	st, isStruct := t.(*types.Struct)
	unknown := t == nil || t == types.Typ[types.Invalid]
	if !isStruct && !unknown {
		return
	}
	for i, elt := range lit.Elts {
		kv, keyed := elt.(*ast.KeyValueExpr)
		switch {
		case keyed:
			if id, ok := kv.Key.(*ast.Ident); ok {
				var ft types.Type
				if isStruct {
					ft = fieldType(st, id.Name)
				}
				r.field(id.Name, ft, source{expr: kv.Value, info: info})
			}
		case isStruct && i < st.NumFields():
			r.field(st.Field(i).Name(), st.Field(i).Type(), source{expr: elt, info: info})
		}
	}
}

func fieldType(st *types.Struct, name string) types.Type {
	for i := range st.NumFields() {
		if f := st.Field(i); f.Name() == name {
			return f.Type()
		}
	}
	return nil
}

// field records a write to a field; one named Owns of a string-slice type,
// or of an unknown type, is a declaration.
func (r *reader) field(name string, t types.Type, src source) {
	r.fields[name] = append(r.fields[name], src)
	if name == "Owns" && (t == nil || isStrings(t)) {
		r.owns = append(r.owns, src)
	}
}

func isStrings(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	if !ok {
		return false
	}
	b, ok := s.Elem().Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func object(info *types.Info, id *ast.Ident) types.Object {
	if obj := info.Defs[id]; obj != nil {
		return obj
	}
	return info.Uses[id]
}

func isPackage(info *types.Info, x ast.Expr) bool {
	id, ok := x.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = info.Uses[id].(*types.PkgName)
	return ok
}
