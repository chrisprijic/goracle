package oraclelint

import (
	"go/ast"
	"regexp"
	"slices"
	"strings"
)

// noUnitTestRule: an oracle file registers its tests only through
// goracle.Property. A Test or Fuzz function there registers properties
// (goracle.Run(t, p), Config.Run, p.Fuzz(f)), directly, in subtests, or
// through helpers, and may set them up around that. It reports:
//
//   - unitTest: a test or subtest that judges by itself: t.Error, t.Fatal
//     and the other failing methods, a call the rule cannot read that gets
//     the test's value and whose result is not kept, such as an assertion, or a helper that does
//     one of these. A t.Fatal or t.Fatalf alone under `if err != nil` is a
//     setup guard when a registration follows it. Also a Benchmark, an
//     Example with an output comment, a subtest whose body comes from its
//     caller, and a call to a helper in another file that registers the
//     body its caller passes.
//   - emptyTest: a test or subtest that registers nothing.
//   - importedRegistration: a call to a helper in another file or package
//     that registers subtests of its own.
//   - incompleteProperty: a registration of a property literal that has
//     no complete execution plan.
//
// A registration inside a helper of the oracle file is reported once,
// where it is written, not at each call.
var noUnitTestRule = &rule{
	name:  "no-unit-test",
	scope: oracleFile,
	messages: map[string]string{
		"unitTest":             "An oracle file registers its tests only through goracle.Property. Put a finite list of inputs in Enumerated, a regression for a generated property in Fixed, a calibration in Calibrations, and a reach check in States. Move any other test to an ordinary test file.",
		"emptyTest":            "This test registers nothing, so it checks nothing. Remove it.",
		"importedRegistration": "This oracle file calls `%s`, which registers tests of its own. An oracle file registers only oracle properties, so register those tests from an ordinary test file.",
		"incompleteProperty":   "This property lacks Model, Driver or Check. Set all three.",
	},
	check: checkNoUnitTest,
}

var exampleOutput = regexp.MustCompile(`(?i)^[[:space:]]*(unordered )?output:`)

func checkNoUnitTest(p *pass) {
	f := p.file
	for _, decl := range f.AST.Decls {
		d, ok := decl.(*ast.FuncDecl)
		if !ok || d.Body == nil {
			continue
		}
		switch testEntry(d) {
		case "Test", "Fuzz":
			p.entry(d)
		case "Benchmark":
			p.report(d.Name.Pos(), "unitTest")
		case "Example":
			if hasOutput(f.AST, d) {
				p.report(d.Name.Pos(), "unitTest")
			}
		}
	}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch c := p.classify(f, ce); c.kind {
		case callSubtest:
			p.subtest(ce)
		case callProperty:
			if slices.ContainsFunc(c.props, incomplete) {
				p.report(ce.Pos(), "incompleteProperty")
			}
		case callHelper:
			if c.helper.file == f {
				break
			}
			switch p.summarize(c.helper).shape {
			case shapeOwn:
				p.report(ce.Pos(), "importedRegistration", c.helper.name)
			case shapeParameter:
				p.report(ce.Pos(), "unitTest")
			}
		}
		return true
	})
}

func incomplete(lit *ast.CompositeLit) bool {
	return keyed(lit, "Model") == nil || keyed(lit, "Driver") == nil || keyed(lit, "Check") == nil
}

// entry judges a top-level Test or Fuzz function.
func (p *pass) entry(d *ast.FuncDecl) {
	switch s := p.summarize(&fn{name: d.Name.Name, file: p.file, typ: d.Type, body: d.Body}); {
	case s.unit():
		p.report(d.Name.Pos(), "unitTest")
	case !s.registers:
		p.report(d.Name.Pos(), "emptyTest")
	}
}

// subtest judges t.Run(name, body) wherever the oracle file writes it. A
// body that is not a literal or function of the project comes from the
// caller, so the rule cannot see it.
func (p *pass) subtest(ce *ast.CallExpr) {
	body := p.function(p.file, ce.Args[1])
	if body == nil {
		p.report(ce.Pos(), "unitTest")
		return
	}
	switch s := p.summarize(body); {
	case s.unit():
		p.report(ce.Pos(), "unitTest")
	case !s.registers:
		p.report(ce.Pos(), "emptyTest")
	}
}

// hasOutput reports whether an example ends in an output comment, which
// makes go test run it.
func hasOutput(f *ast.File, d *ast.FuncDecl) bool {
	var last *ast.CommentGroup
	for _, g := range f.Comments {
		if g.Pos() > d.Body.Lbrace && g.End() < d.Body.Rbrace {
			last = g
		}
	}
	return last != nil && exampleOutput.MatchString(strings.TrimSpace(last.Text()))
}
