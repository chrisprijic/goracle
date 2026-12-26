// Package ownership answers which oracle owns a site in one Go package,
// from source alone.
//
// An owns entry names a production file of the package by its base name,
// alone ("quota.go") or with a declaration after the first "#":
// "quota.go#New", "quota.go#Quota.Spend", or "quota.go#limit". A
// declaration is a unit: a function, a method (named by its receiver's base
// type, as the gap command names mutation sites), or a package-level
// variable or constant. A whole-file entry owns and lists every site in its
// file and nothing else. A declaration entry lists the unit's text and every
// closure in it, and owns those and its static reference tree within the
// package. See docs/ownership.md for the reference rules and limits.
package ownership

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Graph is the static ownership analysis of one package. It is safe for
// concurrent use.
type Graph struct {
	syntax   map[string]Source
	files    map[string][]*unit  // production file base name to its units
	absent   map[string]string   // other .go files of the directory, by why an entry cannot name them
	tests    map[string][]string // top-level test to the base names of the test files that declare it
	declared map[string][]string
	problems []Problem

	mu    sync.Mutex
	ld    *loader                   // the loader that checked the package, which Patched reuses
	trees map[*unit]map[string]bool // memoized reference trees, by "file#name"
}

// Owns reports whether any entry owns the unit symbol of file. A
// whole-file entry owns every symbol of its file, including the empty
// symbol of a site outside any unit. A declaration entry owns the units of
// its reference tree. Entries that name nothing own nothing; Validate
// reports them.
func (g *Graph) Owns(entries []string, file, symbol string) bool {
	for _, entry := range entries {
		source, name, named := strings.Cut(entry, "#")
		if !named {
			if source == file {
				return true
			}
			continue
		}
		if symbol == "" {
			continue
		}
		for _, root := range g.files[source] {
			if root.name == name && g.tree(root)[file+"#"+symbol] {
				return true
			}
		}
	}
	return false
}

// Lists reports whether any entry lists the unit symbol of file, which
// obliges the property to catch its mutants. A whole-file entry lists every
// symbol of its file. A declaration entry lists the unit's own text, its
// closures included, and none of the units it reaches, though Owns gives a
// kill there credit (owners.mjs lines 404 to 432). A value that several
// names share is filed under the first of them, so each lists it.
func (g *Graph) Lists(entries []string, file, symbol string) bool {
	for _, entry := range entries {
		source, name, named := strings.Cut(entry, "#")
		if source == file && (!named || symbol != "" && slices.ContainsFunc(g.files[source], func(u *unit) bool { return u.name == name && u.site == symbol })) {
			return true
		}
	}
	return false
}

// OwnsAny reports whether any entry owns file or one of its units, as
// upstream asks of a source's declarations (owners.mjs lines 485 to 487).
func (g *Graph) OwnsAny(entries []string, file string) bool {
	return g.Owns(entries, file, "") || slices.ContainsFunc(g.files[file], func(u *unit) bool { return g.Owns(entries, file, u.name) })
}

// tree returns the units that root reaches, itself included.
func (g *Graph) tree(root *unit) map[string]bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if tree, ok := g.trees[root]; ok {
		return tree
	}
	tree := map[string]bool{}
	seen := map[*unit]bool{}
	var walk func(*unit)
	walk = func(u *unit) {
		if seen[u] {
			return
		}
		seen[u] = true
		tree[u.file+"#"+u.name] = true
		tree[u.file+"#"+u.site] = true
		for _, next := range u.edges {
			walk(next)
		}
	}
	walk(root)
	g.trees[root] = tree
	return tree
}

// Validate refuses entries that name no production file of the package, or
// no unit of the file they name. It reports every bad entry.
func (g *Graph) Validate(entries []string) error {
	var errs []error
	for _, entry := range entries {
		if err := g.validate(entry); err != nil {
			errs = append(errs, fmt.Errorf("owns entry %q: %w", entry, err))
		}
	}
	return errors.Join(errs...)
}

func (g *Graph) validate(entry string) error {
	source, name, named := strings.Cut(entry, "#")
	units, ok := g.files[source]
	switch {
	case ok && (!named || slices.ContainsFunc(units, func(u *unit) bool { return u.name == name })):
		return nil
	case ok:
		return fmt.Errorf("%s declares no function, method, variable, or constant %q; name one as %s#Func, %s#Type.Method, or %s#Var", source, name, source, source, source)
	case g.absent[source] != "":
		return errors.New(g.absent[source])
	case source != "" && isDir(filepath.Join(g.ld.target.Dir, source)):
		// An entry names a file, or a unit of one (analysis.mjs lines 313
		// to 319).
		return fmt.Errorf("names a directory, %s; name a production file of the package, or a function of one, such as file.go#Func", source)
	case strings.ContainsAny(source, `/\`):
		return fmt.Errorf("name the file by its base name in the package, such as %s", source[strings.LastIndexAny(source, `/\`)+1:])
	default:
		return fmt.Errorf("%s is not a Go source file of the package", source)
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Declarations maps each top-level Test function that writes an Owns field
// to the entries it declares, sorted and without duplicates. It reads the
// test's static reference tree in the package's test files, so it answers
// when the tests fail or do not compile. Problems explains what it could not
// read.
func (g *Graph) Declarations() map[string][]string {
	declared := make(map[string][]string, len(g.declared))
	for test, entries := range maps.All(g.declared) {
		declared[test] = slices.Clone(entries)
	}
	return declared
}

// TestFile returns the base name of the test file that declares the
// top-level test, or "" when no test file that parses does.
func (g *Graph) TestFile(test string) string {
	if files := g.tests[test]; len(files) > 0 {
		return files[0]
	}
	return ""
}

// SharesFile reports whether one test file may declare both top-level tests.
// The package and its external test package can each declare a test of the
// same name, and a test that no file seems to declare may be in any.
func (g *Graph) SharesFile(a, b string) bool {
	x, y := g.tests[a], g.tests[b]
	return len(x) == 0 || len(y) == 0 || slices.ContainsFunc(x, func(file string) bool { return slices.Contains(y, file) })
}

// Problems lists what Declarations could not read: test files that do not
// parse or type-check, and Owns values outside the supported forms.
func (g *Graph) Problems() []Problem { return slices.Clone(g.problems) }

// Problem is a part of the test code that Declarations could not read.
type Problem struct {
	Test     string // top-level test, empty for a whole test file or package
	Position string // file.go:line:column
	Reason   string
}

func (p Problem) Error() string {
	if p.Test == "" {
		return p.Position + ": " + p.Reason
	}
	return p.Position + ": " + p.Test + ": " + p.Reason
}

// Source is the syntax and type information used for ownership. Treat it as
// read-only, except that the instrumenter adds the import names it reserves
// to the file scope.
type Source struct {
	File      *ast.File
	Positions *token.FileSet
	Info      *types.Info
	Package   *types.Package
}

func SourceOf(g *Graph, file string) Source { return g.syntax[file] }

// Patched returns a graph whose production file name holds src, checked with
// the package's other production files, so that an authored mutant's copy
// can be instrumented. Only the syntax and types differ: ownership,
// declarations and problems stay those of the analyzed code. It refuses a
// src that does not parse or type-check.
func (g *Graph) Patched(name string, src []byte) (*Graph, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.syntax[name]; !ok {
		return nil, fmt.Errorf("ownership: %s is not a production file of the package", name)
	}
	target := g.ld.target
	files := make([]*ast.File, len(target.GoFiles))
	for i, file := range target.GoFiles {
		files[i] = g.syntax[file].File
		if file == name {
			f, err := parser.ParseFile(g.ld.fset, filepath.Join(target.Dir, name), src, parser.SkipObjectResolution)
			if err != nil {
				return nil, fmt.Errorf("ownership: %w", err)
			}
			files[i] = f
		}
	}
	var errs []error
	c := g.ld.check(target, target.ImportPath, files, func(err error) { errs = append(errs, err) })
	if len(errs) > 0 {
		return nil, fmt.Errorf("ownership: %s does not type-check: %w", name, errs[0])
	}
	p := &Graph{syntax: map[string]Source{}, files: g.files, absent: g.absent, tests: g.tests, declared: g.declared, problems: g.problems, ld: g.ld, trees: map[*unit]map[string]bool{}}
	for i, file := range target.GoFiles {
		p.syntax[file] = Source{files[i], g.ld.fset, c.info, c.pkg}
	}
	return p, nil
}
