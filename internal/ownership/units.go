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
	// site names the declaration that the sites of text are filed under.
	// It is another name when several names share one initializer.
	site  string
	obj   types.Object
	decl  ast.Node // *ast.FuncDecl or *ast.ValueSpec
	text  ast.Node // the body or initializer whose references the unit owns; nil for none
	typed *checked
	edges []*unit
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
	put := func(id *ast.Ident, symbol, site string, decl, text ast.Node) {
		x := &unit{file: name, name: symbol, site: site, obj: c.info.Defs[id], decl: decl, text: text, typed: c}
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
			put(d.Name, symbol, symbol, d, text)
		case *ast.GenDecl:
			var from *ast.ValueSpec // the spec that gives s its values
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					// A constant without a value repeats the values above it.
					if d.Tok == token.VAR || s.Values != nil || from == nil || len(s.Names) != len(from.Names) {
						from = s
					}
					for i, id := range s.Names {
						if id.Name != "_" {
							put(id, id.Name, Initialized(d, from, i), s, initializer(from, i))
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

// Initialized names the declaration of d that a site in the i-th value of s
// is filed under: the first name that is not blank of those the value
// initializes. One value can initialize every name of s, and the constants
// after s that have no value repeat those of s.
func Initialized(d *ast.GenDecl, s *ast.ValueSpec, i int) string {
	names := slices.Clone(s.Names[i : i+1])
	if len(s.Values) == 1 {
		names = slices.Clone(s.Names)
	}
	for _, spec := range d.Specs {
		r := spec.(*ast.ValueSpec)
		if r.Pos() <= s.Pos() {
			continue
		}
		if d.Tok == token.VAR || r.Values != nil || i >= len(r.Names) {
			break
		}
		names = append(names, r.Names[i])
	}
	return names[max(0, slices.IndexFunc(names, func(id *ast.Ident) bool { return id.Name != "_" }))].Name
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
