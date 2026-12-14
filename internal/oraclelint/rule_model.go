package oraclelint

import (
	"go/ast"
	"go/types"
	"slices"
)

// Reading the clock or ambient randomness can change the verdict on replay,
// even when a helper several calls away performs the read.
var pureModelRule = &rule{
	name:  "pure-model",
	scope: oracleFile,
	messages: map[string]string{
		"impure": "`%s` calls `%s`%s, so %s. Keep it a function of its inputs: draw randomness from the Tape, and let the Driver record the clock or the environment.",
	},
	check: checkPureModel,
}

// pureParts are the function fields of each framework literal, with what
// an ambient read changes for the same input.
var pureParts = map[string]map[string]string{
	"Property": {
		"Model":          "the same history can get a different expectation",
		"ModelWithTrace": "the same history can get a different expectation",
		"Check":          "the same trace can get a different verdict",
		"Relation":       "the same pair of histories can get a different verdict",
		"Reached":        "the same trace can reach a different set of states",
		"Predict":        "the same history can get a different state prediction",
	},
	"GeneratedHistories": {
		"Arbitrary": "the same seed can draw a different history",
		"Accepts":   "the same history can be accepted or refused",
		"Shrink":    "the same failure can shrink to a different history",
	},
	"Plan":               {"Model": "the same trace can get a different expectation"},
	"ConstructedHistory": {"Build": "the same history can be built into a different one"},
	"Calibration":        {"Corrupt": "the same calibration can inject a different fault"},
}

func checkPureModel(p *pass) {
	p.frameworkLiterals(func(lit *ast.CompositeLit, typ string) {
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, _ := kv.Key.(*ast.Ident)
			if key == nil || pureParts[typ][key.Name] == "" {
				continue
			}
			fn := p.function(p.file, kv.Value)
			if fn == nil {
				continue
			}
			if read, ok := p.ambientIn(fn.file, fn.body); ok {
				through := ""
				if read.through != "" {
					through = " through `" + read.through + "`"
				}
				p.report(kv.Pos(), "impure", key.Name, read.call, through, pureParts[typ][key.Name])
			}
		}
	})
}

// Slice elements can omit the type that identifies the framework literal.
func (p *pass) frameworkLiterals(visit func(lit *ast.CompositeLit, typ string)) {
	ast.Inspect(p.file.AST, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || lit.Type == nil {
			return true
		}
		if typ := p.frameworkTypeName(lit.Type); typ != "" {
			visit(lit, typ)
		}
		if array, ok := lit.Type.(*ast.ArrayType); ok {
			if typ := p.frameworkTypeName(array.Elt); typ != "" {
				for _, elt := range lit.Elts {
					if inner, ok := elt.(*ast.CompositeLit); ok && inner.Type == nil {
						visit(inner, typ)
					}
				}
			}
		}
		return true
	})
}

func (p *pass) frameworkTypeName(typ ast.Expr) string {
	for name := range pureParts {
		if p.frameworkType(p.file, typ, name) {
			return name
		}
	}
	return ""
}

// Replay relies on fixed seeds staying constant and on tests honoring
// the seed, path and run count selected by the caller.
var replayableSeedRule = &rule{
	name:  "replayable-seed",
	scope: oracleFile,
	messages: map[string]string{
		"ambientSeed": "This seed comes from `%s`%s, so %s cannot select it and two runs draw different histories. Use a number literal or a constant: Property.Run adds a fresh seed of its own and logs it.",
		"sharedWrite": "`%s` sets %s from code, so the seed, replay, or run count that a command line selects no longer reaches the properties. Set %s only on the command line.",
	},
	check: checkReplayableSeed,
}

func checkReplayableSeed(p *pass) {
	f := p.file
	seedRead := func(at ast.Expr, read ambientRead) {
		through := ""
		if read.through != "" {
			through = " through `" + read.through + "`"
		}
		p.report(at.Pos(), "ambientSeed", read.call, through, p.env.seed)
	}
	p.frameworkLiterals(func(lit *ast.CompositeLit, typ string) {
		if typ != "GeneratedHistories" {
			return
		}
		kv := keyed(lit, "FixedSeeds")
		if kv == nil {
			return
		}
		if ce, ok := kv.Value.(*ast.CallExpr); ok {
			if fn := p.function(f, ce.Fun); fn != nil {
				if read, ok := p.ambientOf(fn); ok {
					seedRead(kv.Value, read)
				}
				return
			}
		}
		elems, _ := p.elements(f, kv.Value)
		for _, e := range elems {
			if read, ok := p.ambientIn(e.file, e.expr); ok {
				seedRead(p.at(e, kv.Value), read)
			}
		}
	})
	ast.Inspect(f.AST, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok || len(ce.Args) == 0 {
			return true
		}
		if _, fixed := p.member(f, ce.Fun, p.framework.path, "FixedSeed"); fixed {
			if read, ok := p.ambientIn(f, ce.Args[0]); ok {
				seedRead(ce.Args[0], read)
			}
		}
		if !p.setsEnvironment(ce) {
			return true
		}
		if name, ok := stringValue(f, ce.Args[0]); ok && slices.Contains(p.env.writes, name) {
			p.report(ce.Pos(), "sharedWrite", types.ExprString(ce.Fun), name, name)
		}
		return true
	})
}

// setsEnvironment reports whether a call writes an environment variable:
// os.Setenv, os.Unsetenv, or Setenv on a test's T, B, F, or TB.
func (p *pass) setsEnvironment(ce *ast.CallExpr) bool {
	if _, ok := p.member(p.file, ce.Fun, "os", "Setenv", "Unsetenv"); ok {
		return true
	}
	sel, ok := ce.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Setenv" && p.testingParam(p.file, sel.X) != ""
}
