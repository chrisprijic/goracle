package declarations

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strconv"
)

// File is what one test file declares, read from its syntax alone, as
// upstream's readDeclarations reads one file for its lint rules.
type File struct {
	// OracleFile reports whether the file writes an Owns field.
	OracleFile bool
	// Entries are the Owns entries the file writes, each once.
	Entries []string
	// Problem is why the last Owns list that could not be read could not.
	Problem string
	// Calls are the file's candidate registration calls: each x.Run(t, ...),
	// since one file cannot tell whether x is goracle or a Config.
	Calls []Call
}

// A Call is a candidate registration call, with its byte offsets.
type Call struct {
	Start, End int
	// Config is the text of the call's receiver, such as goracle or cfg.
	Config string
	// Arguments are the declarations after t.
	Arguments []Argument
}

// An Argument is one declaration a call registers, with its byte offsets.
type Argument struct {
	Start, End int
	// Binding is the package variable the argument names, or empty.
	Binding string
	List    List
}

// List says what a declaration shows of its Owns field.
type List string

// The classes of a declaration's Owns field.
const (
	// Named is an Owns field with entries, or one that is not a list of
	// literal strings, which Problem then names.
	Named List = "named"
	// Empty is an Owns list with no entries.
	Empty List = "empty"
	// Missing is a keyed literal with no Owns field.
	Missing List = "missing"
	// Unknown is a declaration the file does not show as a literal.
	Unknown List = "unknown"
)

// ReadFile reads the test file name, from src when it is not nil. It
// follows a constant, and a variable that the file gives a value once and
// never writes again, as upstream follows a const.
func ReadFile(name string, src []byte) (File, error) {
	if src == nil {
		var err error
		if src, err = os.ReadFile(name); err != nil {
			return File{}, err
		}
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return File{}, err
	}
	// The type check only resolves the file's own names to what declares
	// them, so its errors, as for each import, say nothing here.
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Error: func(error) {}}
	conf.Check("", fset, []*ast.File{f}, info)
	r := &reader{fset: fset, src: src, info: info, values: map[types.Object]ast.Expr{}}
	ast.Inspect(f, r.record)
	var out File
	owns := func(value ast.Expr) {
		entries, problem := r.list(value)
		out.OracleFile = true
		out.Entries = append(out.Entries, entries...)
		out.Problem = cmp.Or(problem, out.Problem)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.KeyValueExpr:
			if isOwns(x.Key) {
				owns(x.Value)
			}
		case *ast.AssignStmt:
			for i, lhs := range x.Lhs {
				if sel, ok := lhs.(*ast.SelectorExpr); ok && isOwns(sel.Sel) && len(x.Lhs) == len(x.Rhs) {
					owns(x.Rhs[i])
				}
			}
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Run" || len(x.Args) == 0 {
				return true
			}
			if _, t := x.Args[0].(*ast.Ident); !t {
				return true
			}
			call := Call{Start: r.offset(x.Pos()), End: r.offset(x.End()), Config: r.text(sel.X)}
			for _, arg := range x.Args[1:] {
				call.Arguments = append(call.Arguments, r.argument(arg, x.Ellipsis.IsValid()))
			}
			out.Calls = append(out.Calls, call)
		}
		return true
	})
	slices.Sort(out.Entries)
	out.Entries = slices.Compact(out.Entries)
	return out, nil
}

type reader struct {
	fset *token.FileSet
	src  []byte
	info *types.Info
	// values holds each name's one value, and nil for a name written again.
	values map[types.Object]ast.Expr
}

// record keeps the value a declaration gives each name, and drops the value
// of a name that n writes in whole or in part.
func (r *reader) record(n ast.Node) bool {
	var names, values []ast.Expr
	switch x := n.(type) {
	case *ast.ValueSpec:
		for _, name := range x.Names {
			names = append(names, name)
		}
		values = x.Values
	case *ast.AssignStmt:
		names, values = x.Lhs, x.Rhs
	case *ast.RangeStmt:
		names = []ast.Expr{x.Key, x.Value}
	}
	for i, e := range names {
		id := root(e)
		if obj := r.info.Defs[id]; obj == nil {
			r.values[r.info.Uses[id]] = nil
		} else if _, written := r.values[obj]; !written && len(names) == len(values) {
			r.values[obj] = values[i]
		}
	}
	return true
}

// root is the name whose value an assignment to e changes, as p for
// p.Owns[0], or nil.
func root(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		default:
			return nil
		}
	}
}

// value is what e holds as the file writes it, through parentheses, & and
// the names it follows, with the package variable or constant it named
// last. The bound ends a walk through variables that name each other.
func (r *reader) value(e ast.Expr) (_ ast.Expr, binding string) {
	for range 10 {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
			continue
		case *ast.UnaryExpr:
			if x.Op == token.AND {
				e = x.X
				continue
			}
		case *ast.Ident:
			if obj := r.info.Uses[x]; r.values[obj] != nil {
				if obj.Parent() == obj.Pkg().Scope() {
					binding = x.Name
				}
				e = r.values[obj]
				continue
			}
		}
		break
	}
	return e, binding
}

// list reads an Owns value: its literal string entries, and why it could
// not read all of them.
func (r *reader) list(e ast.Expr) (entries []string, problem string) {
	v, _ := r.value(e)
	if id, ok := v.(*ast.Ident); ok && id.Name == "nil" {
		return nil, ""
	}
	lit, ok := v.(*ast.CompositeLit)
	if !ok {
		return nil, "its Owns list is not a literal list, so the gap check cannot read what it owns"
	}
	for _, elt := range lit.Elts {
		v, _ := r.value(elt)
		if b, ok := v.(*ast.BasicLit); ok && b.Kind == token.STRING {
			if text, err := strconv.Unquote(b.Value); err == nil {
				entries = append(entries, text)
				continue
			}
		}
		problem = fmt.Sprintf("its Owns entry %s is not a literal string", r.text(elt))
	}
	return entries, problem
}

// argument classifies a declaration that a call registers.
func (r *reader) argument(arg ast.Expr, spread bool) Argument {
	v, binding := r.value(arg)
	a := Argument{Start: r.offset(arg.Pos()), End: r.offset(arg.End()), Binding: binding, List: Unknown}
	lit, ok := v.(*ast.CompositeLit)
	if spread || !ok {
		return a
	}
	a.List = Missing
	for _, elt := range lit.Elts {
		kv, keyed := elt.(*ast.KeyValueExpr)
		if !keyed {
			a.List = Unknown
			break
		}
		if isOwns(kv.Key) {
			a.List = Empty
			if entries, problem := r.list(kv.Value); len(entries) > 0 || problem != "" {
				a.List = Named
			}
		}
	}
	return a
}

func (r *reader) offset(p token.Pos) int { return r.fset.Position(p).Offset }

func (r *reader) text(e ast.Expr) string { return string(r.src[r.offset(e.Pos()):r.offset(e.End())]) }

func isOwns(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "Owns" }
