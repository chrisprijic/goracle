// Package oraclelint reports the shortcuts that let a Go oracle pass
// without enforcing its law, wherever the syntax shows them. It reads
// source without type checking, resolving names across the files of a
// package and into packages of the same module.
package oraclelint

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// Diagnostic is one report. ID names the message within its rule.
type Diagnostic struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Rule    string `json:"rule"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s (%s): %s", d.File, d.Line, d.Column, d.Rule, d.ID, d.Message)
}

// kind is a set of file roles. A file can hold several roles.
type kind uint8

const (
	oracleFile kind = 1 << iota
	productionFile
	testFile
)

type rule struct {
	name     string
	scope    kind
	messages map[string]string
	check    func(*pass)
}

// rules is the registry, in the order the documentation lists them.
var rules = []*rule{
	lawBlockRule,
	noDisabledRule,
	noOracleDisableRule,
	noUnitTestRule,
	oraclePropertyOnlyRule,
	ownsRule,
	probeFormRule,
	pureModelRule,
	replayableSeedRule,
}

type config struct {
	kinds kind
	rules []string
}

var configs = map[string]config{
	"recommended": {kinds: oracleFile, rules: []string{
		"law-block", "no-disabled", "no-oracle-disable", "no-unit-test",
		"oracle-property-only", "owns", "pure-model", "replayable-seed",
	}},
	"production": {kinds: productionFile, rules: []string{"no-oracle-disable", "probe-form"}},
	"strict":     {kinds: oracleFile | productionFile | testFile, rules: nil},
}

// Configs lists the config names.
func Configs() []string {
	names := make([]string, 0, len(configs))
	for name := range configs {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Rules lists the rule names a config runs, prefixed with oracle/.
func Rules(name string) ([]string, error) {
	c, ok := configs[name]
	if !ok {
		return nil, fmt.Errorf("unknown config %q: use %s", name, strings.Join(Configs(), ", "))
	}
	var names []string
	for _, r := range rules {
		if c.rules == nil || slices.Contains(c.rules, r.name) {
			names = append(names, "oracle/"+r.name)
		}
	}
	return names, nil
}

// Options select the config, the directory that relative patterns and
// reported paths start from, and the environment prefix that
// goracle.Configure sets (GORACLE when empty).
type Options struct {
	Config    string
	Dir       string
	EnvPrefix string
}

// Lint reads the packages that patterns name and returns the sorted
// diagnostics of the config. Patterns are directories, directory/... for
// a tree, or Go files; a file limits reports to itself while its whole
// package is read. No pattern means ./... in Dir.
func Lint(opts Options, patterns ...string) ([]Diagnostic, error) {
	if opts.Config == "" {
		opts.Config = "strict"
	}
	c, ok := configs[opts.Config]
	if !ok {
		return nil, fmt.Errorf("unknown config %q: use %s", opts.Config, strings.Join(Configs(), ", "))
	}
	base, err := filepath.Abs(cmp.Or(opts.Dir, "."))
	if err != nil {
		return nil, err
	}
	targets, err := expand(base, patterns)
	if err != nil {
		return nil, err
	}
	l := newLoader(frameworkOf(), cmp.Or(opts.EnvPrefix, protocol.DefaultPrefix))
	var out []Diagnostic
	for _, t := range targets {
		pkgs, err := l.packages(t.dir)
		if err != nil {
			return nil, err
		}
		for _, pkg := range pkgs {
			for _, f := range pkg.Files {
				if !t.includes(f.Path) {
					continue
				}
				roles := l.roles(f)
				for _, r := range rules {
					if c.rules != nil && !slices.Contains(c.rules, r.name) || roles&r.scope&c.kinds == 0 {
						continue
					}
					r.check(&pass{loader: l, rule: r, file: f, base: base, out: &out})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b Diagnostic) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column),
			cmp.Compare(a.Rule, b.Rule), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Message, b.Message))
	})
	return slices.Compact(out), nil
}

// frameworkOf names the goracle package as consumers import it: the root
// of this module, so the rules follow the module path.
func frameworkOf() framework {
	path := strings.TrimSuffix(reflect.TypeFor[Diagnostic]().PkgPath(), "/internal/oraclelint")
	return framework{path: path, name: "goracle"}
}

// roles classifies a file. An oracle file declares a goracle.Property
// literal, or is a test file named oracle_test.go or *_oracle_test.go,
// where the setup skill puts oracles. The framework's own package tests
// the machinery, so it holds no oracle files, and neither does the runner
// in next until it replaces the root package.
func (l *loader) roles(f *File) kind {
	var k kind
	if p := l.importPath(f.Pkg.Dir); p == l.framework.path || p == l.framework.path+"/next" {
		if f.Test {
			return testFile
		}
		return productionFile
	}
	if f.Test {
		k |= testFile
		if base := filepath.Base(f.Path); base == "oracle_test.go" || strings.HasSuffix(base, "_oracle_test.go") {
			k |= oracleFile
		}
	} else {
		k |= productionFile
	}
	if l.declaresProperty(f) {
		k |= oracleFile
	}
	return k
}

func (l *loader) declaresProperty(f *File) bool {
	found := false
	ast.Inspect(f.AST, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok && l.frameworkType(f, lit.Type, "Property") {
			found = true
		}
		return !found
	})
	return found
}

// pass is one rule reading one file.
type pass struct {
	*loader
	rule *rule
	file *File
	base string
	out  *[]Diagnostic
}

func (p *pass) report(pos token.Pos, id string, args ...any) {
	message, ok := p.rule.messages[id]
	if !ok {
		panic("oraclelint: rule " + p.rule.name + " has no message " + id)
	}
	position := p.fset.Position(pos)
	name := position.Filename
	if rel, err := filepath.Rel(p.base, name); err == nil && !strings.HasPrefix(rel, "..") {
		name = rel
	}
	*p.out = append(*p.out, Diagnostic{
		File: name, Line: position.Line, Column: position.Column,
		Rule: "oracle/" + p.rule.name, ID: id, Message: fmt.Sprintf(message, args...),
	})
}

// reportAt reports at a line and column of the pass's file.
func (p *pass) reportAt(line int, id string, args ...any) {
	tf := p.fset.File(p.file.AST.Pos())
	p.report(tf.LineStart(line), id, args...)
}

// properties visits each goracle.Property literal in the pass's file.
func (p *pass) properties(visit func(lit *ast.CompositeLit)) {
	ast.Inspect(p.file.AST, func(n ast.Node) bool {
		if lit, ok := n.(*ast.CompositeLit); ok && p.frameworkType(p.file, lit.Type, "Property") {
			visit(lit)
		}
		return true
	})
}

// testEntry reports whether a function declaration is one that go test
// runs: Test, Fuzz, Benchmark, or Example, by the go test naming rule.
func testEntry(d *ast.FuncDecl) string {
	if d.Recv != nil {
		return ""
	}
	for _, prefix := range []string{"Test", "Fuzz", "Benchmark", "Example"} {
		rest, ok := strings.CutPrefix(d.Name.Name, prefix)
		first, _ := utf8.DecodeRuneInString(rest)
		if ok && !unicode.IsLower(first) && d.Name.Name != "TestMain" {
			return prefix
		}
	}
	return ""
}
