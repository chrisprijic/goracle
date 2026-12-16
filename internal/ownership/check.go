package ownership

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A loader type-checks the package and its tests in one file set, so that
// every package under test resolves to one *types.Package and positions
// identify declarations across them.
type loader struct {
	*listing
	fset     *token.FileSet
	gc       types.Importer
	prod     *types.Package            // the production package, checked from source
	inside   *types.Package            // the package with its internal tests, checked from source
	variants map[string]*types.Package // dependency test variants, checked from source
}

func newLoader(ctx context.Context, l *listing) *loader {
	fset := token.NewFileSet()
	gc := importer.ForCompiler(fset, "gc", func(id string) (io.ReadCloser, error) {
		file, ok := l.exports[id]
		if !ok {
			// An authored mutant can import a package that the package does
			// not, as upstream resolves a patched copy's imports anew
			// (check.mjs lines 3601 to 3645).
			cmd := exec.CommandContext(ctx, "go", "list", "-export", "-f", "{{.Export}}", id)
			cmd.Dir = l.target.Dir
			cmd.WaitDelay = 2 * time.Second // a stop does not wait for a child that holds the output open
			out, _ := cmd.Output()
			file = strings.TrimSpace(string(out))
			l.exports[id] = file
		}
		if file == "" {
			return nil, fmt.Errorf("go list built no export data for %q", id)
		}
		return os.Open(file)
	})
	return &loader{listing: l, fset: fset, gc: gc, variants: map[string]*types.Package{}}
}

// importer resolves the imports of the package that p lists, through p's
// import map, so that the external tests and every dependency they share
// see one package under test. With internal tests, it is the package
// checked from source with them, and each dependency recompiled for the
// tests is checked from source against it: such a dependency's export data
// would hold a copy of the package whose types are not the tests' types.
// Without internal tests, nothing is recompiled, and the package comes from
// export data like its dependents. Any other package comes from export
// data.
func (ld *loader) importer(p *listed) types.Importer {
	return importerFunc(func(path string) (*types.Package, error) {
		id := path
		if mapped, ok := p.ImportMap[path]; ok {
			id = mapped
		}
		under := ld.target.ImportPath
		switch {
		case id == under || id == variant(under, under):
			if ld.inside != nil {
				return ld.inside, nil
			}
			if pkg, err := ld.gc.Import(id); err == nil {
				return pkg, nil
			}
			return ld.prod, nil
		case ld.listing.variants[id] != nil:
			return ld.variant(id)
		}
		return ld.gc.Import(id)
	})
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// variant checks a dependency's test variant from source, or falls back to
// its export data when its source cannot be read.
func (ld *loader) variant(id string) (*types.Package, error) {
	if pkg, ok := ld.variants[id]; ok {
		if pkg == nil {
			return nil, fmt.Errorf("import cycle through %s", id)
		}
		return pkg, nil
	}
	ld.variants[id] = nil
	p := ld.listing.variants[id]
	files := make([]*ast.File, 0, len(p.GoFiles))
	for _, name := range p.GoFiles {
		f, err := parse(ld.fset, p.Dir, name)
		if err != nil || len(p.CgoFiles) > 0 {
			delete(ld.variants, id)
			return ld.gc.Import(id)
		}
		files = append(files, f)
	}
	path, _, _ := strings.Cut(id, " ")
	pkg := ld.check(p, path, files, func(error) {}).pkg
	ld.variants[id] = pkg
	return pkg, nil
}

func parse(fset *token.FileSet, dir, name string) (*ast.File, error) {
	return parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
}

// check type-checks files as the package that p lists, at path.
func (ld *loader) check(p *listed, path string, files []*ast.File, report func(error)) *checked {
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	conf := types.Config{Importer: ld.importer(p), Error: report}
	pkg, _ := conf.Check(path, ld.fset, files, info)
	return &checked{pkg: pkg, info: info}
}

// readTests type-checks the package's test files as `go test` builds them,
// and reads their declarations: the internal tests with the production
// files, and the external test package against that result.
func (ld *loader) readTests(prod *checked, files []*ast.File) (map[string][]string, []Problem) {
	var problems []Problem
	parseAll := func(names []string) (parsed []*ast.File, kept []string) {
		for _, name := range names {
			f, err := parse(ld.fset, ld.target.Dir, name)
			var list scanner.ErrorList
			switch {
			case errors.As(err, &list) && len(list) > 0:
				problems = append(problems, Problem{Position: position(list[0].Pos), Reason: "test file does not parse: " + list[0].Msg})
			case err != nil:
				problems = append(problems, Problem{Position: name, Reason: err.Error()})
			default:
				parsed, kept = append(parsed, f), append(kept, name)
			}
		}
		return parsed, kept
	}
	checkAll := func(p *listed, path string, files []*ast.File) *checked {
		var errs []types.Error
		c := ld.check(p, path, files, func(err error) {
			if e, ok := err.(types.Error); ok && !e.Soft {
				errs = append(errs, e)
			}
		})
		if len(errs) > 0 {
			reason := "test code does not type-check: " + errs[0].Msg
			if len(errs) > 1 {
				reason += fmt.Sprintf(" (and %d more errors)", len(errs)-1)
			}
			problems = append(problems, Problem{Position: position(ld.fset.Position(errs[0].Pos)), Reason: reason})
		}
		return c
	}
	u := newUniverse()
	ld.prod = prod.pkg
	if internal, names := parseAll(ld.target.TestGoFiles); len(internal) > 0 {
		c := checkAll(cmp.Or(ld.internal, ld.target), ld.target.ImportPath, slices.Concat(files, internal))
		ld.inside = c.pkg
		for i, f := range internal {
			u.add(c, names[i], f)
		}
	}
	if external, names := parseAll(ld.target.XTestGoFiles); len(external) > 0 {
		c := checkAll(cmp.Or(ld.external, ld.target), ld.target.ImportPath+"_test", external)
		for i, f := range external {
			u.add(c, names[i], f)
		}
	}
	u.link()
	declared, unread := declare(ld.fset, u)
	return declared, append(problems, unread...)
}

// position formats a position as file.go:line:column.
func position(p token.Position) string {
	return fmt.Sprintf("%s:%d:%d", filepath.Base(p.Filename), p.Line, p.Column)
}
