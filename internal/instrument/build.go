// Package instrument turns the active production source into build overlays.
// Each overlay contains all the choices for that file.
package instrument

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/format"
	"go/scanner"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle/internal/ownership"
)

type Mutation struct {
	ID, Key, File, Function, Operator, Original, Replacement, Evidence, Outside string
	Line, Column, EndLine                                                       int
}

type change struct {
	lo, hi int
	text   string
}
type file struct {
	ownership.Source
	name, alias, owner string
	text               string
	offsets            *token.File
	aliases            map[string]string
	added              []string // packages the overlay imports so it can name their types
	imported           int      // import names tried so far in this file
	hoisted            []string // types the overlay aliases at file level, where no local shadows them
	hoists             map[string]string
	taken              *int // aliases declared so far in this package
	edits              []change
	sites              []Mutation
	ids, keys          map[string]int
	stack              []ast.Node
}

func Build(graph *ownership.Graph, sources map[string][]byte) (map[string][]byte, []Mutation, error) {
	overlay := map[string][]byte{}
	var all []Mutation
	var taken int
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		source := ownership.SourceOf(graph, name)
		if source.File == nil {
			return nil, nil, fmt.Errorf("%s is not an active production file", name)
		}
		f := file{Source: source, name: name, text: string(sources[name]), alias: "__og", aliases: map[string]string{}, hoists: map[string]string{}, taken: &taken, ids: map[string]int{}, keys: map[string]int{}}
		for strings.Contains(f.text, f.alias) {
			f.alias += "_"
		}
		f.offsets = source.Positions.File(source.File.Pos())
		if f.offsets.Size() != len(f.text) {
			return nil, nil, fmt.Errorf("%s changed during analysis", name)
		}
		for _, imp := range source.File.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			if path == "github.com/chrisprijic/goracle/site" {
				return nil, nil, fmt.Errorf("%s already imports the generated site runtime", name)
			}
			if imp.Name != nil {
				f.aliases[path] = imp.Name.Name
			} else {
				for _, pkg := range source.Package.Imports() {
					if pkg.Path() == path {
						f.aliases[path] = pkg.Name()
					}
				}
			}
		}
		for _, d := range source.File.Decls {
			switch n := d.(type) {
			case *ast.FuncDecl:
				if n.Body == nil {
					continue
				}
				f.owner = n.Name.Name
				if n.Recv != nil {
					f.owner = ownership.Receiver(n.Recv.List[0].Type) + "." + f.owner
				}
				f.visit(n.Body)
			case *ast.GenDecl:
				if n.Tok != token.VAR {
					continue
				}
				for _, spec := range n.Specs {
					v := spec.(*ast.ValueSpec)
					for i, value := range v.Values {
						f.owner = v.Names[min(i, len(v.Names)-1)].Name
						f.visit(value)
					}
				}
			}
		}
		if len(f.edits) == 0 {
			continue
		}
		at := f.offsets.Offset(source.File.Name.End())
		imports := "\nimport " + f.alias + " \"github.com/chrisprijic/goracle/site\"\n"
		// The aliases go last: the file's own imports must stay first.
		body := f.render(at, len(f.text)) + "\n"
		for _, typ := range f.hoisted {
			body += "type " + f.hoists[typ] + " = " + typ + "\n"
		}
		for _, path := range f.added {
			// A name can be reserved for a site that was then left alone.
			if strings.Contains(body, f.aliases[path]+".") {
				imports += "import " + f.aliases[path] + " " + strconv.Quote(path) + "\n"
			}
		}
		src := f.text[:at] + imports + body
		pretty, err := format.Source([]byte(src))
		if err != nil {
			return nil, nil, fmt.Errorf("instrumenting %s: %w", name, err)
		}
		overlay[name] = pretty
		all = append(all, f.sites...)
	}
	return overlay, all, nil
}

func (f *file) original(n ast.Node) string {
	return f.text[f.offsets.Offset(n.Pos()):f.offsets.Offset(n.End())]
}
func (f *file) code(n ast.Node) string {
	return f.render(f.offsets.Offset(n.Pos()), f.offsets.Offset(n.End()))
}

func (f *file) render(lo, hi int) string {
	var b strings.Builder
	first := len(f.edits)
	for first > 0 && f.edits[first-1].lo >= lo {
		first--
	}
	for _, e := range f.edits[first:] {
		if e.hi > hi || e.lo >= hi {
			break
		}
		b.WriteString(f.text[lo:e.lo])
		b.WriteString(e.text)
		lo = e.hi
	}
	b.WriteString(f.text[lo:hi])
	return b.String()
}
func (f *file) replace(n ast.Node, s string) {
	lo, hi := f.offsets.Offset(n.Pos()), f.offsets.Offset(n.End())
	i := len(f.edits)
	for i > 0 && f.edits[i-1].lo >= lo {
		i--
	}
	j := i
	for j < len(f.edits) && f.edits[j].hi <= hi {
		j++
	}
	f.edits = slices.Replace(f.edits, i, j, change{lo, hi, s})
}

func (f *file) add(n ast.Node, pos token.Pos, op, from, to string) string {
	p := f.offsets.PositionFor(pos, false)
	base := fmt.Sprintf("%s:%d:%d", f.name, p.Line, p.Column)
	id := base
	if f.ids[base] > 0 {
		id += ":" + op
	}
	f.ids[base]++
	var anchor ast.Node = n
	for _, x := range slices.Backward(f.stack) {
		if _, ok := x.(ast.Stmt); ok {
			anchor = x
			break
		}
	}
	// The key is the file, the function, the operator, and the tokens of
	// the innermost statement that holds the site, joined by single spaces,
	// with ~n for the nth repeat of one anchor in a function, so it survives
	// reformatting and edits elsewhere (report.mjs lines 17 to 21 and 55 to
	// 66).
	var buf bytes.Buffer
	_ = format.Node(&buf, token.NewFileSet(), anchor)
	var sc scanner.Scanner
	sc.Init(token.NewFileSet().AddFile("", -1, buf.Len()), buf.Bytes(), nil, 0)
	var words []string
	for {
		_, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.SEMICOLON || lit == ";" {
			words = append(words, cmp.Or(lit, tok.String()))
		}
	}
	key := fmt.Sprintf("%s#%s:%s:%s", f.name, f.owner, op, strings.Join(words, " "))
	f.keys[key]++
	if f.keys[key] > 1 {
		key += "~" + strconv.Itoa(f.keys[key])
	}
	m := Mutation{ID: id, Key: key, File: f.name, Function: f.owner, Line: p.Line, Column: p.Column, EndLine: f.offsets.PositionFor(n.End(), false).Line, Operator: op, Original: from, Replacement: to}
	f.sites = append(f.sites, m)
	return strconv.Quote(id)
}

// importable applies Go's internal and vendor rules to an import the file
// does not already have.
func importable(from, path string) bool {
	p := "/" + path + "/"
	if strings.Contains(p, "/vendor/") {
		return false
	}
	i := strings.LastIndex(p, "/internal/")
	if i < 0 {
		return true
	}
	parent := strings.Trim(p[:i], "/")
	return parent != "" && (from == parent || strings.HasPrefix(from, parent+"/"))
}

// typeName writes t as source that names it at pos. A package the file does
// not import gets an import in the overlay. A name that a local declaration
// shadows at pos gets an alias at file level, where it still means the type.
// The result is "" when no source can name t: the type is unexported from
// another package, that package cannot be imported from here, or the shadowed
// type is itself local to a function.
func (f *file) typeName(t types.Type, pos token.Pos) string {
	if t == nil {
		return ""
	}
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsUntyped != 0 {
		if b.Kind() == types.UntypedNil {
			return ""
		}
		t = types.Default(t)
	}
	if _, ok := t.(*types.Tuple); ok {
		return ""
	}
	s := types.TypeString(t, func(p *types.Package) string {
		if p == f.Package {
			return ""
		}
		name, ok := f.aliases[p.Path()]
		if (!ok || name == "_") && importable(f.Package.Path(), p.Path()) {
			name = f.fresh("", &f.imported)
			f.aliases[p.Path()] = name
			f.added = append(f.added, p.Path())
			// Declare the name in the file scope, as the overlay will, so
			// that Eval resolves it below.
			f.Package.Scope().Innermost(f.File.Name.Pos()).Insert(types.NewPkgName(token.NoPos, f.Package, name, p))
		}
		if name == "." {
			return ""
		}
		return name
	})
	if f.names(s, t, pos) {
		return s
	}
	if !f.names(s, t, f.File.Name.Pos()) {
		return ""
	}
	if alias, ok := f.hoists[s]; ok {
		return alias
	}
	alias := f.fresh("T", f.taken)
	f.hoists[s] = alias
	f.hoisted = append(f.hoisted, s)
	return alias
}

// fresh returns the next name of a kind that no file of the package declares.
// An import must avoid those names as much as a package-level alias must.
func (f *file) fresh(kind string, n *int) string {
	for {
		*n++
		if name := f.alias + kind + strconv.Itoa(*n); f.Package.Scope().Lookup(name) == nil {
			return name
		}
	}
}

// names reports whether the source s means the type t at pos. The package
// clause stands for the file scope.
func (f *file) names(s string, t types.Type, pos token.Pos) bool {
	tv, err := types.Eval(f.Positions, f.Package, pos, s)
	return err == nil && tv.IsType() && types.Identical(tv.Type, t)
}

func (f *file) visit(root ast.Node) {
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil {
			i := len(f.stack) - 1
			var parent ast.Node
			if i > 0 {
				parent = f.stack[i-1]
			}
			f.rewriteAfterChildren(f.stack[i], parent)
			f.stack = f.stack[:i]
			return true
		}
		switch x := n.(type) {
		case *ast.TypeSpec, *ast.FuncType, *ast.ArrayType, *ast.StructType, *ast.InterfaceType:
			return false
		case *ast.GenDecl:
			if x.Tok == token.CONST {
				return false
			}
		case *ast.CallExpr:
			// A probe call only reports the path production took, so its
			// arguments get no sites, however the file imports it.
			var name *ast.Ident
			switch fun := ast.Unparen(x.Fun).(type) {
			case *ast.Ident:
				name = fun
			case *ast.SelectorExpr:
				name = fun.Sel
			}
			if fn, ok := f.Info.Uses[name].(*types.Func); ok && fn.FullName() == "github.com/chrisprijic/goracle/probe.Report" {
				return false
			}
		}
		f.stack = append(f.stack, n)
		return true
	})
}
