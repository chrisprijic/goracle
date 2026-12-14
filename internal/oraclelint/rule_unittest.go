package oraclelint

import (
	"go/ast"
	"regexp"
	"strings"
)

// noUnitTestRule: an oracle file registers its tests only through
// goracle.Property. A Test or Fuzz function there may only register
// properties (p.Run(t), p.Fuzz(f)), declare them, call t.Parallel or
// t.Helper, run a subtest that does the same, or call a helper that does
// the same, in any file of the package or in a module package. It
// reports:
//
//   - unitTest: a Test or Fuzz function that does anything else, a
//     Benchmark, an Example with an output comment, a subtest whose body
//     does anything else or comes from its caller, and a call to a helper
//     in another file that registers the body its caller passes.
//   - emptyTest: a test or subtest that registers nothing.
//   - importedRegistration: a call to a helper in another file or package
//     that registers subtests of its own.
//   - incompleteProperty: a registration of a property whose literal the
//     rule cannot see, or whose literal has no complete execution plan.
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
		"incompleteProperty":   "Declare the property as a visible composite literal with Resolve or pair Driver with Model, ModelWithTrace or Relation.",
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
			lit := c.prop.lit
			if !completePlan(lit) {
				p.report(ce.Pos(), "incompleteProperty")
			}
		}
		return true
	})
}

func completePlan(lit *ast.CompositeLit) bool {
	if lit == nil {
		return false
	}
	if keyed(lit, "Resolve") != nil {
		return true
	}
	return keyed(lit, "Driver") != nil && (keyed(lit, "Model") != nil ||
		keyed(lit, "ModelWithTrace") != nil || keyed(lit, "Relation") != nil)
}

// entry judges a top-level Test or Fuzz function. Statements that another
// report covers where they are written do not make it a unit test.
func (p *pass) entry(d *ast.FuncDecl) {
	f := p.file
	unit := false
	for _, stmt := range d.Body.List {
		if p.cleanStmt(f, stmt) {
			continue
		}
		es, ok := stmt.(*ast.ExprStmt)
		if !ok {
			unit = true
			continue
		}
		ce, ok := es.X.(*ast.CallExpr)
		if !ok {
			unit = true
			continue
		}
		switch c := p.classify(f, ce); {
		case c.kind == callSubtest:
		case c.kind != callHelper:
			unit = true
		case p.summarize(c.helper).shape == shapeNone:
			unit = true
		case c.helper.file == f:
		case p.summarize(c.helper).shape == shapeOwn:
			p.report(ce.Pos(), "importedRegistration", c.helper.name)
		default:
			p.report(ce.Pos(), "unitTest")
		}
	}
	switch {
	case unit:
		p.report(d.Name.Pos(), "unitTest")
	case !p.summarize(&fn{name: d.Name.Name, file: f, typ: d.Type, body: d.Body}).registers:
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
	case !s.clean:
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
