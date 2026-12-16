package oraclelint

import (
	"fmt"
	"go/ast"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// noDisabledRule reports the edits that stop an oracle's laws from
// running while every test still passes:
//
//   - t.Skip, t.Skipf, or t.SkipNow on a test's T, F, or B, written in the
//     oracle file or reached through a helper in another file or package,
//     except under `if skip, _ := run.SkipsReplay(); skip`, the guard that
//     Fuzz needs under a project prefix.
//   - A registration (goracle.Run(t, p), p.Fuzz(f), t.Run, or a helper
//     that registers) that runs only under a condition: in a branch of an
//     if, switch, or select, or after an earlier statement that can return.
//     Run selects a replay through GORACLE_REPLAY on its own, so no
//     condition is needed for one.
//   - goracle.Run, p.Fuzz, t.Run, or t.Skip passed around as a value.
//   - A generated property whose literal Runs is at most 1.
//   - A read of a private replay variable: an environment name under
//     GORACLE_ or PREFIX_ that ends in _SEED, _PATH, _PROPERTY, _UNIT,
//     _RUNS, or _REPLAY, other than the shared ones the framework reads:
//     PREFIX_SEED, PREFIX_PATH, PREFIX_PROPERTY, PREFIX_UNIT, and
//     GORACLE_REPLAY, where PREFIX is the prefix that Config.EnvPrefix sets.
//   - A //go:build or // +build constraint on an oracle file.
//   - A TestMain in the package's test files that calls m.Run only under
//     a condition, or never, itself or through goleak.VerifyTestMain or a
//     function it hands m to.
var noDisabledRule = &rule{
	name:  "no-disabled",
	scope: oracleFile,
	messages: map[string]string{
		"skip":            "`%s` stops this test from enforcing its law%s. Remove it. Keep a known counterexample as a named case that fails until the fix lands.",
		"guarded":         "This registration runs only under a condition%s, so its laws can stop running in ordinary runs. Register it unconditionally: Run selects a replay through %s on its own.",
		"alias":           "`%s` is passed around as a value, so the rule cannot see what it registers or switches off. Call it directly.",
		"singleRun":       "A generated property with Runs of %d checks at most one random history per campaign. Raise Runs, and keep a known history as a named case.",
		"replayVariable":  "`%s` selects a replay or a run count outside the shared variables (%s), so the printed replay command cannot reach it. Take the seed, path, and run count from Config.Read, or let Run read them.",
		"buildConstraint": "This oracle file builds only under `%s`, so go test skips its laws in other builds. Remove the constraint.",
		"testMain":        "`TestMain`%s calls m.Run only under a condition, or never, so this file's laws can stop running. Call m.Run unconditionally.",
	},
	check: checkNoDisabled,
}

var replayVariable = regexp.MustCompile(`_(PATH|PROPERTY|REPLAY|RUNS|SEED|UNIT)$`)

// env holds the environment variables the framework reads: the ones code
// may read, and the ones only a command line may set.
type env struct {
	prefix         string
	seed           string
	shared, writes []string
}

func envFor(prefix string) env {
	name := func(k protocol.Key) string { return prefix + "_" + string(k) }
	shared := []string{name(protocol.Seed), name(protocol.Path), name(protocol.Property), name(protocol.Unit), string(protocol.Replay)}
	return env{prefix: prefix, seed: name(protocol.Seed), shared: shared, writes: append(slices.Clone(shared), name(protocol.RunsMultiplier))}
}

// private reports whether a variable is a replay variable of the
// framework's or the project's prefix that the framework does not read.
// A name under another prefix, such as TESTDATA_PATH, is the project's own.
func (e env) private(name string) bool {
	prefixed := strings.HasPrefix(name, protocol.DefaultPrefix+"_") || strings.HasPrefix(name, e.prefix+"_")
	return prefixed && replayVariable.MatchString(name) && !slices.Contains(e.shared, name)
}

func checkNoDisabled(p *pass) {
	f := p.file
	if c := buildConstraint(f.AST); c != nil {
		p.report(c.Pos(), "buildConstraint", c.Text)
	}
	walk(f.AST, func(n ast.Node, stack []ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			p.disabledCall(x, stack)
		case *ast.SelectorExpr:
			if p.methodValue(x) {
				if parent, ok := stack[len(stack)-1].(*ast.CallExpr); !ok || parent.Fun != x {
					p.report(x.Pos(), "alias", types.ExprString(x))
				}
			}
		}
		return true
	})
	p.frameworkLiterals(func(lit *ast.CompositeLit, typ string) {
		if typ != "Generated" {
			return
		}
		runs := keyed(lit, "Runs")
		if runs == nil || keyed(lit, "Arbitrary") == nil {
			return
		}
		if n, ok := intValue(f, runs.Value); ok && n <= 1 {
			p.report(runs.Value.Pos(), "singleRun", n)
		}
	})
	p.testMain()
}

func (p *pass) disabledCall(ce *ast.CallExpr, stack []ast.Node) {
	f := p.file
	if p.readsEnvironment(ce) {
		if v, ok := stringValue(f, ce.Args[0]); ok && p.env.private(v) {
			p.report(ce.Pos(), "replayVariable", v, strings.Join(p.env.shared, ", "))
		}
		return
	}
	switch c := p.classify(f, ce); c.kind {
	case callSkip:
		if !p.replaySkip(f, ce, stack) {
			p.report(ce.Pos(), "skip", c.name, "")
		}
	case callProperty, callSubtest:
		if guarded(stack, ce) {
			p.report(ce.Pos(), "guarded", "", string(protocol.Replay))
		}
	case callHelper:
		h := p.summarize(c.helper)
		elsewhere := c.helper.file != f
		switch {
		case h.registers && guarded(stack, ce):
			p.report(ce.Pos(), "guarded", "", string(protocol.Replay))
		case h.guarded && elsewhere:
			p.report(ce.Pos(), "guarded", " inside `"+c.helper.name+"`", string(protocol.Replay))
		}
		if h.skip != "" && elsewhere && p.passesTesting(f, ce) {
			p.report(ce.Pos(), "skip", h.skip, " through `"+h.skipper+"`")
		}
	}
}

// readsEnvironment reports whether a call reads one environment variable:
// os.Getenv, os.LookupEnv, or syscall.Getenv.
func (p *pass) readsEnvironment(ce *ast.CallExpr) bool {
	_, osRead := p.member(p.file, ce.Fun, "os", "Getenv", "LookupEnv")
	_, sysRead := p.member(p.file, ce.Fun, "syscall", "Getenv")
	return (osRead || sysRead) && len(ce.Args) == 1
}

// methodValue reports whether a selector names a registration or a skip
// that the rule follows only when it is called.
func (p *pass) methodValue(sel *ast.SelectorExpr) bool {
	switch sel.Sel.Name {
	case "Fuzz":
		_, ok := p.property(p.file, sel.X)
		return ok
	case "Run":
		_, ok := p.member(p.file, sel, p.framework.path, "Run")
		return ok || p.testingParam(p.file, sel.X) != ""
	case "Skip", "Skipf", "SkipNow":
		return p.testingParam(p.file, sel.X) != ""
	}
	return false
}

// testMain reports a TestMain of the package's test binary that calls
// m.Run only under a condition. Internal and external test files share
// one binary, so every test file of the directory counts.
func (p *pass) testMain() {
	pkgs, _ := p.packages(p.file.Pkg.Dir)
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			if !f.Test {
				continue
			}
			for _, decl := range f.AST.Decls {
				d, ok := decl.(*ast.FuncDecl)
				if !ok || d.Recv != nil || d.Name.Name != "TestMain" || d.Body == nil || p.runsAlways(f, d.Body, 0) {
					continue
				}
				if f == p.file {
					p.report(d.Name.Pos(), "testMain", "")
				} else {
					at := p.fset.Position(d.Name.Pos())
					p.report(p.file.AST.Name.Pos(), "testMain", fmt.Sprintf(" in %s:%d", filepath.Base(at.Filename), at.Line))
				}
			}
		}
	}
}

// runsAlways reports whether a body calls m.Run unconditionally: itself,
// through goleak.VerifyTestMain, or through a function it hands m to.
func (p *pass) runsAlways(f *File, body *ast.BlockStmt, depth int) bool {
	runs := false
	walk(body, func(n ast.Node, stack []ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if runs || !ok || guarded(stack, ce) {
			return !runs
		}
		sel, _ := ce.Fun.(*ast.SelectorExpr)
		_, leak := p.member(f, ce.Fun, "go.uber.org/goleak", "VerifyTestMain")
		h := p.function(f, ce.Fun)
		runs = sel != nil && sel.Sel.Name == "Run" && p.testingParam(f, sel.X) == "M" || leak ||
			h != nil && depth < 8 && p.passesTesting(f, ce) && p.runsAlways(h.file, h.body, depth+1)
		return !runs
	})
	return runs
}
