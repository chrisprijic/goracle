package declarations

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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

// ReadFile reads the test file name, from src when it is not nil. A value
// is followed through the variables and constants of the file that hold
// one value, in the enclosing blocks and at package level.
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
	r := &reader{fset: fset, src: src, global: map[string]ast.Expr{}}
	for _, decl := range f.Decls {
		if d, ok := decl.(*ast.GenDecl); ok {
			r.bind(d, r.global)
		}
	}
	var out File
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch x := n.(type) {
		case *ast.KeyValueExpr:
			if isOwns(x.Key) {
				entries, problem := r.list(x.Value, stack)
				out.OracleFile = true
				out.Entries = append(out.Entries, entries...)
				out.Problem = cmp.Or(problem, out.Problem)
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
				call.Arguments = append(call.Arguments, r.argument(arg, stack, x.Ellipsis.IsValid()))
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
	fset   *token.FileSet
	src    []byte
	global map[string]ast.Expr // the package variables that hold one value
}

// bind records the variables and constants a declaration gives one value
// each.
func (r *reader) bind(d *ast.GenDecl, into map[string]ast.Expr) {
	for _, spec := range d.Specs {
		if s, ok := spec.(*ast.ValueSpec); ok && len(s.Names) == len(s.Values) {
			for i, name := range s.Names {
				into[name.Name] = s.Values[i]
			}
		}
	}
}

// value is what e holds as the file writes it, through parentheses, & and
// the names it follows, with the package variable or constant it named
// last. stack holds the nodes that enclose e. A name that refers back to
// itself stops the walk.
func (r *reader) value(e ast.Expr, stack []ast.Node) (ast.Expr, string) {
	binding := ""
	for range 10 {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return e, binding
			}
			e = x.X
		case *ast.Ident:
			v, local := r.local(x, stack)
			switch {
			case local && v == nil:
				return e, binding
			case local:
				e = v
			case r.global[x.Name] != nil:
				e, binding, stack = r.global[x.Name], x.Name, nil
			default:
				return e, binding
			}
		default:
			return e, binding
		}
	}
	return e, binding
}

// local finds the innermost definition of id in the blocks and functions
// that enclose it: its one value, or nil when a parameter or a definition
// with no one value binds it. local is false when none binds it.
func (r *reader) local(id *ast.Ident, stack []ast.Node) (ast.Expr, bool) {
	for i := len(stack) - 1; i >= 0; i-- {
		var fields *ast.FieldList
		switch s := stack[i].(type) {
		case *ast.BlockStmt:
			var found ast.Expr
			bound := false
			for _, stmt := range s.List {
				if stmt.Pos() >= id.Pos() {
					break
				}
				defined := map[string]ast.Expr{}
				switch d := stmt.(type) {
				case *ast.AssignStmt:
					for j, lhs := range d.Lhs {
						if name, ok := lhs.(*ast.Ident); ok && d.Tok == token.DEFINE {
							defined[name.Name] = nil
							if len(d.Lhs) == len(d.Rhs) {
								defined[name.Name] = d.Rhs[j]
							}
						}
					}
				case *ast.DeclStmt:
					r.bind(d.Decl.(*ast.GenDecl), defined)
				}
				if v, ok := defined[id.Name]; ok {
					found, bound = v, true
				}
			}
			if bound {
				return found, true
			}
		case *ast.FuncDecl:
			fields = s.Type.Params
		case *ast.FuncLit:
			fields = s.Type.Params
		}
		if fields != nil {
			for _, field := range fields.List {
				if slices.ContainsFunc(field.Names, func(n *ast.Ident) bool { return n.Name == id.Name }) {
					return nil, true
				}
			}
		}
	}
	return nil, false
}

// list reads an Owns value: its literal string entries, and why it could
// not read all of them.
func (r *reader) list(e ast.Expr, stack []ast.Node) (entries []string, problem string) {
	v, _ := r.value(e, stack)
	if id, ok := v.(*ast.Ident); ok && id.Name == "nil" {
		return nil, ""
	}
	lit, ok := v.(*ast.CompositeLit)
	if !ok {
		return nil, "its Owns list is not a literal list, so the gap check cannot read what it owns"
	}
	for _, elt := range lit.Elts {
		v, _ := r.value(elt, stack)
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
func (r *reader) argument(arg ast.Expr, stack []ast.Node, spread bool) Argument {
	v, binding := r.value(arg, stack)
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
			if entries, problem := r.list(kv.Value, stack); len(entries) > 0 || problem != "" {
				a.List = Named
			}
		}
	}
	return a
}

func (r *reader) offset(p token.Pos) int { return r.fset.Position(p).Offset }

func (r *reader) text(e ast.Expr) string { return string(r.src[r.offset(e.Pos()):r.offset(e.End())]) }

func isOwns(e ast.Expr) bool { id, ok := e.(*ast.Ident); return ok && id.Name == "Owns" }
