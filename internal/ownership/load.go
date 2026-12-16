package ownership

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// listed is the part of a `go list -json` record that the analysis reads.
type listed struct {
	ImportPath, Dir, Export, ForTest                             string
	DepOnly                                                      bool
	GoFiles, CgoFiles, TestGoFiles, XTestGoFiles, IgnoredGoFiles []string
	ImportMap                                                    map[string]string
	Error                                                        *struct{ Err string }
}

// A listing is what `go list -deps -test -export` says about a package:
// the package, its internal and external test packages (nil without test
// files of that kind), the test variants of its dependencies (packages
// recompiled for its tests because they import it), and every package's
// export data file, by package ID.
type listing struct {
	target, internal, external *listed
	variants                   map[string]*listed
	exports                    map[string]string
}

// Analyze reads the Go package in dir, an absolute directory: the reference
// graph of its production files and the Owns declarations of its tests. It
// refuses a package whose production code uses cgo, does not parse, or does
// not type-check. Test files that do not parse or type-check never refuse:
// Declarations reads them as far as it can and Problems says what it could
// not read. The go commands it runs end when ctx does.
func Analyze(ctx context.Context, dir string) (*Graph, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("ownership: %q is not an absolute package directory", dir)
	}
	l, err := list(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("ownership: %w", err)
	}
	target := l.target
	if len(target.CgoFiles) > 0 {
		return nil, fmt.Errorf("ownership: %s uses cgo in %s; the analysis reads pure Go packages only", target.ImportPath, strings.Join(target.CgoFiles, ", "))
	}
	if target.Error != nil {
		return nil, fmt.Errorf("ownership: go list in %s: %s", dir, target.Error.Err)
	}
	ld := newLoader(ctx, l)
	files := make([]*ast.File, len(target.GoFiles))
	for i, name := range target.GoFiles {
		if files[i], err = parse(ld.fset, target.Dir, name); err != nil {
			return nil, fmt.Errorf("ownership: %w", err)
		}
	}
	var errs []error
	prod := ld.check(target, target.ImportPath, files, func(err error) { errs = append(errs, err) })
	if len(errs) > 0 {
		return nil, fmt.Errorf("ownership: the production code of %s does not type-check: %w", target.ImportPath, errs[0])
	}
	u := newUniverse()
	g := &Graph{syntax: map[string]Source{}, files: map[string][]*unit{}, absent: map[string]string{}, ld: ld, trees: map[*unit]map[string]bool{}}
	for i, name := range target.GoFiles {
		g.syntax[name] = Source{files[i], ld.fset, prod.info, prod.pkg}
		g.files[name] = nil
		u.add(prod, name, files[i])
	}
	u.link()
	for _, x := range u.units {
		g.files[x.file] = append(g.files[x.file], x)
	}
	for _, name := range slices.Concat(target.TestGoFiles, target.XTestGoFiles) {
		g.absent[name] = name + " is a test file; name the production file it tests"
	}
	for _, name := range target.IgnoredGoFiles {
		g.absent[name] = name + " is excluded from this build by its name or build constraints"
	}
	g.declared, g.problems = ld.readTests(prod, files)
	return g, nil
}

// list runs `go list` in dir.
func list(ctx context.Context, dir string) (*listing, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-e", "-export", "-deps", "-test",
		"-json=ImportPath,Dir,Export,ForTest,DepOnly,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,IgnoredGoFiles,ImportMap,Error", ".")
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second // a stop does not wait for a child that holds the output open
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list in %s: %v\n%s", dir, err, bytes.TrimSpace(stderr.Bytes()))
	}
	var all []*listed
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		p := new(listed)
		if err := dec.Decode(p); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("go list in %s: %w", dir, err)
		}
		all = append(all, p)
	}
	l := &listing{variants: map[string]*listed{}, exports: map[string]string{}}
	roots := map[string]bool{}
	for _, p := range all {
		l.exports[p.ImportPath] = p.Export
		if !p.DepOnly && p.ForTest == "" {
			roots[p.ImportPath] = true
		}
	}
	for _, p := range all {
		if base, ok := strings.CutSuffix(p.ImportPath, ".test"); !p.DepOnly && p.ForTest == "" && !(ok && roots[base]) && l.target == nil {
			l.target = p // the first root that is not a generated test main package
		}
	}
	if l.target == nil {
		return nil, fmt.Errorf("go list found no package in %s", dir)
	}
	path := l.target.ImportPath
	for _, p := range all {
		switch {
		case p.ForTest != path:
		case p.ImportPath == variant(path, path):
			l.internal = p
		case p.ImportPath == variant(path+"_test", path):
			l.external = p
		case p.DepOnly:
			l.variants[p.ImportPath] = p
		}
	}
	return l, nil
}

// variant is the ID that go list gives a package recompiled for the tests
// of the package at path.
func variant(pkg, path string) string { return pkg + " [" + path + ".test]" }
