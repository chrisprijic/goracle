package oraclelint

import (
	"bufio"
	"cmp"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// File is one parsed Go file and the names its imports bind.
type File struct {
	Path    string
	AST     *ast.File
	Pkg     *Package
	Test    bool
	imports map[string]string
	dots    []string
}

// Package is the files of one directory that share a package clause, with
// the package-level declarations the rules resolve across those files.
type Package struct {
	Dir     string
	Name    string
	Files   []*File
	decls   map[string]binding
	methods map[string]*ast.FuncDecl
}

type module struct{ root, path string }

// loader parses each directory once and resolves imports of the enclosing
// module to directories, so helpers in other files and packages are read.
type loader struct {
	fset      *token.FileSet
	framework framework
	env       env
	dirs      map[string][]*Package
	modules   map[string]module
	memo      memo
}

func newLoader(fw framework, prefix string) *loader {
	return &loader{
		fset:      token.NewFileSet(),
		framework: fw,
		env:       envFor(prefix),
		dirs:      make(map[string][]*Package),
		modules:   make(map[string]module),
		memo:      newMemo(),
	}
}

// packages parses every Go file in dir and groups the files by package name.
func (l *loader) packages(dir string) ([]*Package, error) {
	if pkgs, ok := l.dirs[dir]; ok {
		return pkgs, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*Package)
	var pkgs []*Package
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		file := filepath.Join(dir, name)
		syntax, err := parser.ParseFile(l.fset, file, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		pkg := byName[syntax.Name.Name]
		if pkg == nil {
			pkg = &Package{Dir: dir, Name: syntax.Name.Name, decls: make(map[string]binding), methods: make(map[string]*ast.FuncDecl)}
			byName[pkg.Name] = pkg
			pkgs = append(pkgs, pkg)
		}
		pkg.Files = append(pkg.Files, &File{Path: file, AST: syntax, Pkg: pkg, Test: strings.HasSuffix(name, "_test.go")})
	}
	l.dirs[dir] = pkgs
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			l.index(f)
		}
	}
	return pkgs, nil
}

// index records a file's imports and its package-level declarations.
func (l *loader) index(f *File) {
	f.imports = make(map[string]string)
	for _, spec := range f.AST.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		// Until the runner in next replaces the root package, an import of
		// it reads as the framework.
		if p == l.framework.path+"/next" {
			p = l.framework.path
		}
		switch {
		case spec.Name == nil:
			f.imports[l.packageName(p, f.Pkg.Dir)] = p
		case spec.Name.Name == ".":
			f.dots = append(f.dots, p)
		case spec.Name.Name != "_":
			f.imports[spec.Name.Name] = p
		}
	}
	pkg := f.Pkg
	for _, decl := range f.AST.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				if d.Name.Name != "init" && d.Name.Name != "_" {
					pkg.decls[d.Name.Name] = binding{file: f, decl: d}
				}
			} else if len(d.Recv.List) == 1 {
				pkg.methods[receiverName(d.Recv.List[0].Type)+"."+d.Name.Name] = d
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, name := range s.Names {
						b := bindingOf(f, name.Name, s)
						b.constant = d.Tok == token.CONST
						pkg.decls[name.Name] = b
					}
				case *ast.TypeSpec:
					pkg.decls[s.Name.Name] = binding{file: f, decl: s}
				}
			}
		}
	}
}

func receiverName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.StarExpr:
		return receiverName(x.X)
	case *ast.IndexExpr:
		return receiverName(x.X)
	case *ast.IndexListExpr:
		return receiverName(x.X)
	case *ast.ParenExpr:
		return receiverName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return "?"
}

// packageName is the name an unnamed import binds: the framework's own
// name, the package clause of a module-local package, or the last path
// element without a major-version suffix.
func (l *loader) packageName(importPath, fromDir string) string {
	if importPath == l.framework.path {
		return l.framework.name
	}
	if pkg := l.imported(importPath, fromDir); pkg != nil {
		return pkg.Name
	}
	parts := strings.Split(importPath, "/")
	name := parts[len(parts)-1]
	if len(parts) > 1 && len(name) > 1 && name[0] == 'v' && strings.Trim(name[1:], "0123456789") == "" {
		name = parts[len(parts)-2]
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "go-"), "-go")
	return strings.ReplaceAll(strings.TrimSuffix(name, ".go"), "-", "_")
}

// imported is the package that importPath names inside the module that
// encloses fromDir, or nil for the standard library, another module, the
// framework, or a directory that does not parse.
func (l *loader) imported(importPath, fromDir string) *Package {
	if importPath == l.framework.path {
		return nil
	}
	mod := l.moduleOf(fromDir)
	if mod.path == "" || (importPath != mod.path && !strings.HasPrefix(importPath, mod.path+"/")) {
		return nil
	}
	dir := filepath.Join(mod.root, filepath.FromSlash(strings.TrimPrefix(importPath, mod.path)))
	pkgs, err := l.packages(dir)
	if err != nil {
		return nil
	}
	var best *Package
	count := func(p *Package) int {
		return len(slices.DeleteFunc(slices.Clone(p.Files), func(f *File) bool { return f.Test }))
	}
	for _, p := range pkgs {
		if n := count(p); n > 0 && (best == nil || n > count(best)) {
			best = p
		}
	}
	return best
}

// importPath is the import path of a directory inside its module, or "".
func (l *loader) importPath(dir string) string {
	mod := l.moduleOf(dir)
	rel, err := filepath.Rel(mod.root, dir)
	if mod.path == "" || err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	if rel == "." {
		return mod.path
	}
	return mod.path + "/" + filepath.ToSlash(rel)
}

// moduleOf finds the go.mod that encloses dir and reads its module path.
func (l *loader) moduleOf(dir string) module {
	if mod, ok := l.modules[dir]; ok {
		return mod
	}
	var mod module
	if data, err := os.Open(filepath.Join(dir, "go.mod")); err == nil {
		scanner := bufio.NewScanner(data)
		for scanner.Scan() {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "module"); ok {
				if p, err := strconv.Unquote(strings.TrimSpace(rest)); err == nil {
					rest = p
				}
				mod = module{root: dir, path: strings.TrimSpace(rest)}
				break
			}
		}
		data.Close()
	} else if parent := filepath.Dir(dir); parent != dir {
		mod = l.moduleOf(parent)
	}
	l.modules[dir] = mod
	return mod
}

// target is one directory to lint: every file, or only the named files.
type target struct {
	dir   string
	all   bool
	files []string
}

func (t *target) includes(file string) bool { return t.all || slices.Contains(t.files, file) }

// expand turns command-line patterns into directories: a directory, a
// directory followed by /... for its tree, or a Go file. Trees skip
// testdata, vendor, and names that start with a dot or underscore, as the
// go command does.
func expand(base string, patterns []string) ([]*target, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	byDir := make(map[string]*target)
	add := func(dir, file string) {
		t := byDir[dir]
		if t == nil {
			t = &target{dir: dir}
			byDir[dir] = t
		}
		if file == "" {
			t.all = true
		} else {
			t.files = append(t.files, file)
		}
	}
	for _, pattern := range patterns {
		p := pattern
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		if filepath.Base(p) == "..." {
			root := filepath.Dir(p)
			err := filepath.WalkDir(root, func(dir string, entry os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.IsDir() {
					return nil
				}
				name := entry.Name()
				if dir != root && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
					return filepath.SkipDir
				}
				if hasGoFiles(dir) {
					add(dir, "")
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			continue
		}
		info, err := os.Stat(p)
		switch {
		case err != nil:
			return nil, err
		case info.IsDir():
			add(p, "")
		case strings.HasSuffix(p, ".go"):
			add(filepath.Dir(p), p)
		default:
			return nil, fmt.Errorf("%s is not a Go file or directory", pattern)
		}
	}
	targets := slices.Collect(maps.Values(byDir))
	slices.SortFunc(targets, func(a, b *target) int { return cmp.Compare(a.dir, b.dir) })
	return targets, nil
}

func hasGoFiles(dir string) bool {
	entries, _ := os.ReadDir(dir)
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && strings.HasSuffix(e.Name(), ".go")
	})
}

// buildConstraint is the file's //go:build or // +build line, if any.
func buildConstraint(f *ast.File) *ast.Comment {
	for _, group := range f.Comments {
		if group.Pos() >= f.Package {
			break
		}
		for _, c := range group.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return c
			}
		}
	}
	return nil
}
