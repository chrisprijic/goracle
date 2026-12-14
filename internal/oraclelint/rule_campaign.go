package oraclelint

import (
	"go/ast"
	"go/types"
)

// oraclePropertyOnlyRule: an oracle file runs its generated histories
// through goracle.Property and no other campaign. Only a construction
// makes a state's reach required, so a raw campaign reaches the states
// its law needs only where the seed draws them. The rule reports a call
// of a property-testing library (rawCampaigns), the framework's
// hand-written campaign adapter goracle.RunCampaign, which belongs in an
// ordinary test file, a native fuzz target f.Fuzz written outside
// Property.Fuzz, and Property.Evaluate, which checks one history with no
// reach, determinism check, or calibration.
var oraclePropertyOnlyRule = &rule{
	name:  "oracle-property-only",
	scope: oracleFile,
	messages: map[string]string{
		"rawCampaign": "`%s` runs a raw property campaign, which " + rawHint,
		"rawFuzz":     "`%s` runs a raw fuzz target, which " + rawHint + " Fuzz through `Property.Fuzz(f)`.",
		"rawEvaluate": "`%s` checks a history outside the property's campaign, so no reach, determinism check, or calibration runs with it. Put the history in the property's Cases.",
	},
	check: checkOraclePropertyOnly,
}

const rawHint = "declares no constructed histories, so the states its law needs are reached only where the seed draws them. Declare the law with goracle.Property: its Constructed histories build each required state, so that reach is required."

// rawCampaigns are the property-testing entry points of the standard
// library and common modules, by import path.
var rawCampaigns = map[string][]string{
	"testing/quick":                    {"Check", "CheckEqual"},
	"pgregory.net/rapid":               {"Check", "MakeCheck", "MakeFuzz"},
	"github.com/leanovate/gopter/prop": {"ForAll", "ForAll1", "ForAllNoShrink", "ForAllNoShrink1"},
}

func checkOraclePropertyOnly(p *pass) {
	f := p.file
	ast.Inspect(f.AST, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for path, names := range rawCampaigns {
			if _, ok := p.member(f, ce.Fun, path, names...); ok {
				p.report(ce.Pos(), "rawCampaign", types.ExprString(ce.Fun))
				return true
			}
		}
		if _, ok := p.member(f, ce.Fun, p.framework.path, "RunCampaign"); ok {
			p.report(ce.Pos(), "rawCampaign", types.ExprString(ce.Fun))
			return true
		}
		sel, ok := ce.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "Fuzz":
			if p.testingParam(f, sel.X) == "F" {
				p.report(ce.Pos(), "rawFuzz", types.ExprString(sel))
			}
		case "Evaluate":
			if _, ok := p.property(f, sel.X); ok {
				p.report(ce.Pos(), "rawEvaluate", types.ExprString(sel))
			}
		}
		return true
	})
}
