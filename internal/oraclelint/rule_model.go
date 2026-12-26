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
		"impure": "`%s` calls `%s`%s, so %s. Keep it a function of its inputs: draw randomness from the Arbitrary, and let the Driver record the clock or the environment.",
	},
	check: checkPureModel,
}

// propertyParts are the function fields of a property literal, with what
// an ambient read changes for the same input.
var propertyParts = map[string]string{
	"Resolve": "the same history can get a different plan",
	"Model":   "the same plan can get a different expectation",
	"Check":   "the same trace can get a different verdict",
	"Reached": "the same trace can reach a different set of states",
	"Predict": "the same plan can get a different state prediction",
}

// pureParts are the function fields of each framework literal, with what
// an ambient read changes for the same input.
var pureParts = map[string]map[string]string{
	"Property":           propertyParts,
	"ResolvedProperty":   propertyParts,
	"Generated":          {"Arbitrary": "the same seed can draw a different history"},
	"ConstructedHistory": {"Build": "the same history can be built into a different one"},
}

const corruptPart = "the same calibration can inject a different fault"

func checkPureModel(p *pass) {
	impure := func(at ast.Node, part string, value ast.Expr, changes string) {
		// A gen combinator or a factory call holds its functions in its
		// arguments.
		file, body := p.file, ast.Node(value)
		if fn := p.function(p.file, value); fn != nil {
			file, body = fn.file, fn.body
		}
		read, ok := p.ambientIn(file, body)
		if !ok && part == "Arbitrary" {
			read, ok = p.generator(p.file, value)
		}
		if ok {
			through := ""
			if read.through != "" {
				through = " through `" + read.through + "`"
			}
			p.report(at.Pos(), "impure", part, read.call, through, changes)
		}
	}
	p.frameworkLiterals(func(lit *ast.CompositeLit, typ string) {
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, _ := kv.Key.(*ast.Ident)
			if key != nil && pureParts[typ][key.Name] != "" {
				impure(kv, key.Name, kv.Value, pureParts[typ][key.Name])
			}
		}
	})
	ast.Inspect(p.file.AST, func(n ast.Node) bool {
		if ce, ok := n.(*ast.CallExpr); ok && len(ce.Args) == 1 {
			if _, ok := p.member(p.file, ce.Fun, p.framework.path, "Corrupt"); ok {
				impure(ce, "Corrupt", ce.Args[0], corruptPart)
			}
		}
		return true
	})
}

// generator finds an ambient read that a generator expression reaches
// through the names it uses, since generators are usually written as
// variables: a variable or function of any file of the package or of a
// module package, followed through call arguments, the elements of a
// literal, and what a called function returns. A field of a variable is
// opaque, since its other fields may read.
func (p *pass) generator(f *File, expr ast.Expr) (read ambientRead, ok bool) {
	if fn := p.function(f, expr); fn != nil {
		return p.declared(fn.file, fn.name, fn.body, returned(fn.body))
	}
	var parts []ast.Expr
	var b binding
	var name string
	switch x := expr.(type) {
	case *ast.ParenExpr:
		parts = []ast.Expr{x.X}
	case *ast.CallExpr:
		parts = append([]ast.Expr{x.Fun}, x.Args...)
	case *ast.CompositeLit:
		for _, elt := range x.Elts {
			if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
				elt = kv.Value
			}
			parts = append(parts, elt)
		}
	case *ast.Ident:
		b, _ = f.lookup(x)
		name = x.Name
	case *ast.SelectorExpr:
		b, _ = p.external(f, x)
		name = x.Sel.Name
	}
	if b.value != nil {
		return p.declared(b.file, name, b.value, []ast.Expr{b.value})
	}
	for _, part := range parts {
		if read, ok = p.generator(f, part); ok {
			break
		}
	}
	return read, ok
}

// declared finds the ambient read of the declaration name, in its root or
// through the generators it yields, once for each root.
func (p *pass) declared(f *File, name string, root ast.Node, yields []ast.Expr) (ambientRead, bool) {
	if r, ok := p.memo.generators[root]; ok {
		return *r, r.call != ""
	}
	r := &ambientRead{}
	p.memo.generators[root] = r
	read, ok := p.ambientIn(f, root)
	for _, e := range yields {
		if ok {
			break
		}
		read, ok = p.generator(f, e)
	}
	if ok && read.through == "" {
		read.through = name
	}
	*r = read
	return read, ok
}

// returned lists what a function body returns, without the returns of the
// function literals inside it.
func returned(body *ast.BlockStmt) (results []ast.Expr) {
	ast.Inspect(body, func(n ast.Node) bool {
		if r, ok := n.(*ast.ReturnStmt); ok {
			results = append(results, r.Results...)
		}
		_, nested := n.(*ast.FuncLit)
		return !nested
	})
	return results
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
		"ambientSeed": "This seed comes from `%s`%s, so %s cannot select it and two runs draw different histories. Use a number literal or a constant: Run adds a fresh seed of its own and logs it.",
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
		if typ != "Generated" {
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
		if sel, ok := ce.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "DeclareFixedSeed" {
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
