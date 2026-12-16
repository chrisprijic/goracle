package oraclelint

import (
	"go/ast"
	"go/token"
	"strconv"
)

// framework is the goracle package as consumers import it.
type framework struct{ path, name string }

// binding is what an identifier names: a declaration in some file, with
// the value and type that declaration gives that name.
type binding struct {
	file     *File
	decl     ast.Node
	value    ast.Expr
	typ      ast.Expr
	constant bool
}

func bindingOf(f *File, name string, decl any) binding {
	b := binding{file: f}
	switch d := decl.(type) {
	case *ast.ValueSpec:
		b.decl, b.typ = d, d.Type
		for i, n := range d.Names {
			if n.Name == name && len(d.Values) == len(d.Names) {
				b.value = d.Values[i]
			}
		}
	case *ast.AssignStmt:
		b.decl = d
		if len(d.Lhs) == len(d.Rhs) {
			for i, lhs := range d.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name == name {
					b.value = d.Rhs[i]
				}
			}
		}
		if u, ok := b.value.(*ast.UnaryExpr); ok && u.Op == token.RANGE {
			b.value = nil
		}
	case *ast.Field:
		b.decl, b.typ = d, d.Type
	case *ast.FuncDecl:
		b.decl = d
	case *ast.TypeSpec:
		b.decl = d
	}
	return b
}

// lookup resolves an identifier: through the parser's scopes inside its
// file, then through the package-level declarations of the other files.
func (f *File) lookup(id *ast.Ident) (binding, bool) {
	if id.Obj != nil {
		b := bindingOf(f, id.Name, id.Obj.Decl)
		b.constant = id.Obj.Kind == ast.Con
		return b, b.decl != nil
	}
	b, ok := f.Pkg.decls[id.Name]
	return b, ok
}

// qualified names the package member that expr selects: pkg.Name through
// an import, or a bare name of a dot-imported framework.
func (f *File) qualified(expr ast.Expr, fw framework) (path, name string) {
	switch x := expr.(type) {
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok || id.Obj != nil {
			return "", ""
		}
		if _, shadowed := f.Pkg.decls[id.Name]; shadowed {
			return "", ""
		}
		if p, ok := f.imports[id.Name]; ok {
			return p, x.Sel.Name
		}
	case *ast.Ident:
		if x.Obj != nil {
			return "", ""
		}
		if _, declared := f.Pkg.decls[x.Name]; declared {
			return "", ""
		}
		for _, dot := range f.dots {
			if dot == fw.path {
				return dot, x.Name
			}
		}
	}
	return "", ""
}

// member reports whether expr selects one of names from the package path.
func (l *loader) member(f *File, expr ast.Expr, path string, names ...string) (string, bool) {
	p, name := f.qualified(expr, l.framework)
	if p != path {
		return "", false
	}
	for _, n := range names {
		if n == name {
			return name, true
		}
	}
	return name, len(names) == 0
}

// propertyTypes are the framework's names for a property type.
var propertyTypes = []string{"Property", "ResolvedProperty"}

// frameworkType reports whether a type expression is one of the
// framework's generic type names, a pointer to it, or a package alias of
// it.
func (l *loader) frameworkType(f *File, typ ast.Expr, names ...string) bool {
	return l.frameworkTypeSeen(f, typ, names, 0)
}

func (l *loader) frameworkTypeSeen(f *File, typ ast.Expr, names []string, depth int) bool {
	if depth > 8 {
		return false
	}
	switch t := typ.(type) {
	case *ast.StarExpr:
		return l.frameworkTypeSeen(f, t.X, names, depth+1)
	case *ast.ParenExpr:
		return l.frameworkTypeSeen(f, t.X, names, depth+1)
	case *ast.IndexExpr:
		return l.frameworkTypeSeen(f, t.X, names, depth+1)
	case *ast.IndexListExpr:
		return l.frameworkTypeSeen(f, t.X, names, depth+1)
	case *ast.SelectorExpr:
		_, ok := l.member(f, t, l.framework.path, names...)
		return ok
	case *ast.Ident:
		if _, ok := l.member(f, t, l.framework.path, names...); ok {
			return true
		}
		if b, ok := f.lookup(t); ok {
			if spec, ok := b.decl.(*ast.TypeSpec); ok && spec.Assign.IsValid() {
				return l.frameworkTypeSeen(b.file, spec.Type, names, depth+1)
			}
		}
	}
	return false
}

// property resolves expr to a goracle.Property value: the composite
// literal that writes it, or a nil literal when only a declared type or a
// function result shows the type.
func (l *loader) property(f *File, expr ast.Expr) (*ast.CompositeLit, bool) {
	return l.value(f, expr, propertyTypes, 0)
}

// config reports whether expr is a goracle.Config value.
func (l *loader) config(f *File, expr ast.Expr) bool {
	_, ok := l.value(f, expr, []string{"Config"}, 0)
	return ok
}

// value resolves expr to a value of one of the framework's types names.
func (l *loader) value(f *File, expr ast.Expr, names []string, depth int) (*ast.CompositeLit, bool) {
	if depth > 8 {
		return nil, false
	}
	switch x := expr.(type) {
	case *ast.ParenExpr:
		return l.value(f, x.X, names, depth+1)
	case *ast.StarExpr:
		return l.value(f, x.X, names, depth+1)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return l.value(f, x.X, names, depth+1)
		}
	case *ast.CompositeLit:
		if l.frameworkType(f, x.Type, names...) {
			return x, true
		}
	case *ast.Ident:
		if b, ok := f.lookup(x); ok {
			return l.bindingValue(b, names, depth)
		}
	case *ast.SelectorExpr:
		if b, ok := l.external(f, x); ok {
			return l.bindingValue(b, names, depth)
		}
	case *ast.CallExpr:
		if fn := l.function(f, x.Fun); fn != nil && fn.typ.Results != nil && len(fn.typ.Results.List) == 1 {
			return nil, l.frameworkType(fn.file, fn.typ.Results.List[0].Type, names...)
		}
	}
	return nil, false
}

func (l *loader) bindingValue(b binding, names []string, depth int) (*ast.CompositeLit, bool) {
	if b.value != nil {
		if lit, ok := l.value(b.file, b.value, names, depth+1); ok {
			return lit, true
		}
	}
	return nil, b.typ != nil && l.frameworkType(b.file, b.typ, names...)
}

// external resolves pkg.Name to an exported declaration of a package in
// the same module.
func (l *loader) external(f *File, sel *ast.SelectorExpr) (binding, bool) {
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Obj != nil {
		return binding{}, false
	}
	p, ok := f.imports[id.Name]
	if !ok {
		return binding{}, false
	}
	pkg := l.imported(p, f.Pkg.Dir)
	if pkg == nil {
		return binding{}, false
	}
	b, ok := pkg.decls[sel.Sel.Name]
	return b, ok && !b.file.Test && ast.IsExported(sel.Sel.Name)
}

// fn is a function body the rules can read, with the name a report uses.
type fn struct {
	name string
	file *File
	typ  *ast.FuncType
	body *ast.BlockStmt
}

// function resolves a callee or a function value to a body: a literal, a
// package function in any file, a variable bound to a literal, or an
// exported function of a module package. Methods are not resolved.
func (l *loader) function(f *File, expr ast.Expr) *fn {
	switch x := expr.(type) {
	case *ast.ParenExpr:
		return l.function(f, x.X)
	case *ast.FuncLit:
		return &fn{file: f, typ: x.Type, body: x.Body}
	case *ast.IndexExpr:
		return l.function(f, x.X)
	case *ast.IndexListExpr:
		return l.function(f, x.X)
	case *ast.Ident:
		if b, ok := f.lookup(x); ok {
			return bindingFunction(x.Name, b)
		}
	case *ast.SelectorExpr:
		if b, ok := l.external(f, x); ok {
			return bindingFunction(x.Sel.Name, b)
		}
	}
	return nil
}

func bindingFunction(name string, b binding) *fn {
	if d, ok := b.decl.(*ast.FuncDecl); ok && d.Body != nil {
		return &fn{name: name, file: b.file, typ: d.Type, body: d.Body}
	}
	if lit, ok := b.value.(*ast.FuncLit); ok {
		return &fn{name: name, file: b.file, typ: lit.Type, body: lit.Body}
	}
	return nil
}

// testingParam reports which testing type an identifier's parameter has:
// T, F, B, TB, or M, or "" for any other value.
func (l *loader) testingParam(f *File, expr ast.Expr) string {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return ""
	}
	b, ok := f.lookup(id)
	if _, isField := b.decl.(*ast.Field); !ok || !isField {
		return ""
	}
	typ := b.typ
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if name, ok := l.member(b.file, typ, "testing", "T", "F", "B", "TB", "M"); ok {
		return name
	}
	return ""
}

// paramOf reports whether an identifier is a parameter of fn or of a
// literal nested in its body: the caller of fn supplies its value.
func paramOf(expr ast.Expr, fn *fn) bool {
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := fn.file.lookup(id)
	field, isField := b.decl.(*ast.Field)
	return ok && isField && b.file == fn.file && field.Pos() >= fn.typ.Pos() && field.End() <= fn.body.End()
}

// stringValue is the text of a string literal, or of a constant bound to one.
func stringValue(f *File, expr ast.Expr) (string, bool) {
	switch x := expr.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			return s, err == nil
		}
	case *ast.ParenExpr:
		return stringValue(f, x.X)
	case *ast.Ident:
		if b, ok := f.lookup(x); ok && b.constant && b.value != nil {
			return stringValue(b.file, b.value)
		}
	}
	return "", false
}

// intValue is the value of an integer literal, or of a constant bound to one.
func intValue(f *File, expr ast.Expr) (int64, bool) {
	switch x := expr.(type) {
	case *ast.BasicLit:
		if x.Kind == token.INT {
			n, err := strconv.ParseInt(x.Value, 0, 64)
			return n, err == nil
		}
	case *ast.ParenExpr:
		return intValue(f, x.X)
	case *ast.UnaryExpr:
		if x.Op == token.SUB {
			n, ok := intValue(f, x.X)
			return -n, ok
		}
	case *ast.Ident:
		if b, ok := f.lookup(x); ok && b.constant && b.value != nil {
			return intValue(b.file, b.value)
		}
	}
	return 0, false
}

// element is one element of a slice value and the file that writes it.
type element struct {
	expr ast.Expr
	file *File
}

// elements reads a slice value as its elements, through parentheses,
// constants and variables in any file of the package or of a module
// package, append, slices.Concat, and slices.Clone. opaque reports a part
// it could not read, which may hold elements unseen.
func (l *loader) elements(f *File, expr ast.Expr) ([]element, bool) {
	return l.elementsSeen(f, expr, 0)
}

func (l *loader) elementsSeen(f *File, expr ast.Expr, depth int) (elems []element, opaque bool) {
	if depth > 8 {
		return nil, true
	}
	switch x := expr.(type) {
	case *ast.ParenExpr:
		return l.elementsSeen(f, x.X, depth+1)
	case *ast.CompositeLit:
		for _, elt := range x.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				elt = kv.Value
			}
			elems = append(elems, element{elt, f})
		}
		return elems, false
	case *ast.Ident:
		if b, ok := f.lookup(x); ok && b.value != nil {
			return l.elementsSeen(b.file, b.value, depth+1)
		} else if !ok && x.Name == "nil" {
			return nil, false
		}
	case *ast.SelectorExpr:
		if b, ok := l.external(f, x); ok && b.value != nil {
			return l.elementsSeen(b.file, b.value, depth+1)
		}
	case *ast.CallExpr:
		var lists []ast.Expr
		if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "append" && id.Obj == nil && len(x.Args) > 0 {
			lists = []ast.Expr{x.Args[0]}
			rest := x.Args[1:]
			if x.Ellipsis.IsValid() {
				lists = append(lists, rest[len(rest)-1])
				rest = rest[:len(rest)-1]
			}
			for _, e := range rest {
				elems = append(elems, element{e, f})
			}
		} else if _, ok := l.member(f, x.Fun, "slices", "Concat", "Clone"); ok {
			lists = x.Args
		} else {
			return nil, true
		}
		for _, list := range lists {
			e, o := l.elementsSeen(f, list, depth+1)
			elems, opaque = append(elems, e...), opaque || o
		}
		return elems, opaque
	}
	return nil, true
}

// at is where a report about an element sits: the element when the pass's
// file writes it, or else the expression that reached it.
func (p *pass) at(e element, fallback ast.Expr) ast.Expr {
	if e.file == p.file {
		return e.expr
	}
	return fallback
}

// keyed is the value of a composite literal's keyed field, or nil.
func keyed(lit *ast.CompositeLit, key string) *ast.KeyValueExpr {
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == key {
				return kv
			}
		}
	}
	return nil
}

// walk visits every node under root with its ancestors, outermost first.
func walk(root ast.Node, visit func(n ast.Node, stack []ast.Node) bool) {
	var stack []ast.Node
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if !visit(n, stack) {
			return false
		}
		stack = append(stack, n)
		return true
	})
}
