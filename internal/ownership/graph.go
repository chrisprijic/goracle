// Package ownership answers which oracle owns a site in one Go package,
// from source alone.
//
// An owns entry names a production file of the package by its base name,
// alone ("quota.go") or with a declaration after the first "#":
// "quota.go#New", "quota.go#Quota.Spend", or "quota.go#limit". A
// declaration is a unit: a function, a method (named by its receiver's base
// type, as the gap command names mutation sites), or a package-level
// variable or constant. A whole-file entry owns every site in its file and
// nothing else. A declaration entry owns the unit's text, every closure in
// it, and its static reference tree within the package. See
// docs/ownership.md for the reference rules and limits.
package ownership

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"sync"
)

// Graph is the static ownership analysis of one package. It is safe for
// concurrent use.
type Graph struct {
	syntax   map[string]Source
	files    map[string][]*unit // production file base name to its units
	absent   map[string]string  // other .go files of the directory, by why an entry cannot name them
	declared map[string][]string
	problems []Problem

	mu    sync.Mutex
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
	case strings.ContainsAny(source, `/\`):
		return fmt.Errorf("name the file by its base name in the package, such as %s", source[strings.LastIndexAny(source, `/\`)+1:])
	default:
		return fmt.Errorf("%s is not a Go source file of the package", source)
	}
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
