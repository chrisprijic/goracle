package ownership

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// A unit is a top-level declaration that an owns entry can name.
type unit struct {
	file, name string
	// shared names the declaration that the sites of text are filed under
	// when several names share one initializer.
	shared string
	obj    types.Object
	decl   ast.Node // *ast.FuncDecl or *ast.ValueSpec
	text   ast.Node // the body or initializer whose references the unit owns; nil for none
	typed  *checked
	edges  []*unit
}

// checked is one type-checked package.
type checked struct {
	pkg  *types.Package
	info *types.Info
}

// A universe indexes the units of one or more type-checked packages that
// share a file set, so references resolve across them by position.
type universe struct {
	units []*unit
	byPos map[token.Pos]*unit
	named []*types.Named // package-level named types, the candidates of interface dispatch
}

func newUniverse() *universe { return &universe{byPos: map[token.Pos]*unit{}} }

// add indexes the units of one file of c.
func (u *universe) add(c *checked, name string, file *ast.File) {
	put := func(id *ast.Ident, symbol string, decl, text ast.Node) {
		x := &unit{file: name, name: symbol, obj: c.info.Defs[id], decl: decl, text: text, typed: c}
		u.units = append(u.units, x)
		u.byPos[id.Pos()] = x
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			symbol := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				symbol = Receiver(d.Recv.List[0].Type) + "." + symbol
			}
			var text ast.Node
			if d.Body != nil {
				text = d.Body
			}
			put(d.Name, symbol, d, text)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for i, id := range s.Names {
						if id.Name != "_" {
							put(id, id.Name, s, initializer(s, i))
							if len(s.Values) == 1 && len(s.Names) > 1 {
								u.units[len(u.units)-1].shared = Initialized(s, 0)
							}
						}
					}
				case *ast.TypeSpec:
					if tn, ok := c.info.Defs[s.Name].(*types.TypeName); ok && !tn.IsAlias() {
						if n, ok := tn.Type().(*types.Named); ok {
							u.named = append(u.named, n)
						}
					}
				}
			}
		}
	}
}

// initializer is the expression that gives the i-th name of a value spec
// its value: its own, or the one multi-valued expression all names share.
func initializer(s *ast.ValueSpec, i int) ast.Node {
	switch {
	case len(s.Values) == len(s.Names):
		return s.Values[i]
	case len(s.Values) == 1:
		return s.Values[0]
	}
	return nil
}

// Initialized names the declaration that a site in the i-th value of s is
// filed under: the value's own name, or the first name that is not blank
// when all names share one value.
func Initialized(s *ast.ValueSpec, i int) string {
	if len(s.Values) != len(s.Names) {
		i = max(0, slices.IndexFunc(s.Names, func(id *ast.Ident) bool { return id.Name != "_" }))
	}
	return s.Names[i].Name
}

// Receiver names a method's receiver by its base type, as the gap command
// names mutation sites: "T" for T, *T, T[P], and (*T).
func Receiver(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.StarExpr:
		return Receiver(x.X)
	case *ast.IndexExpr:
		return Receiver(x.X)
	case *ast.IndexListExpr:
		return Receiver(x.X)
	case *ast.ParenExpr:
		return Receiver(x.X)
	case *ast.Ident:
		return x.Name
	}
	return "?"
}

// link resolves every unit's edges.
func (u *universe) link() {
	for _, x := range u.units {
		x.edges = u.references(x)
	}
}
