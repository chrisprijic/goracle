package oraclelint

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"slices"
)

// probeFormRule: a state probe in production code has one form,
//
//	probe.Report(ctx, "package#state", condition)
//
// an expression statement with exactly those three arguments. Go evaluates
// every argument before the call, even when ctx carries no oracle run, so
// an argument may not allocate, receive from a channel, or hide work in a
// function literal: no func literal, <-, new, make, append, or &T{}. A
// call is allowed, since a syntactic rule cannot prove one pure. The
// context must be able to carry an oracle run, so it is not
// context.Background() or context.TODO(). Every other mention of Report,
// such as a method value, a go or defer statement, or an assignment, is
// reported.
var probeFormRule = &rule{
	name:  "probe-form",
	scope: productionFile,
	messages: map[string]string{
		"probeForm": "`%s` may be called only as a state probe: one expression statement, `probe.Report(ctx, \"package#state\", condition)`, with a context that can carry an oracle run (not context.Background or context.TODO), a name literal of the form package#state, and arguments without a func literal, channel receive, new, make, append, or &T{}.",
	},
	check: checkProbeForm,
}

var probeName = regexp.MustCompile(`^[a-z][a-z0-9_]*#[a-zA-Z][a-zA-Z0-9.-]*$`)

var allocating = []string{"append", "make", "new"}

func checkProbeForm(p *pass) {
	owned := make(map[ast.Expr]bool)
	var mentions []ast.Expr
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ExprStmt:
			if ce, ok := x.X.(*ast.CallExpr); ok && p.isProbe(ce.Fun) && p.probeStatement(ce) {
				owned[ce.Fun] = true
			}
		case *ast.SelectorExpr:
			if p.isProbe(x) {
				mentions = append(mentions, x)
			} else {
				ast.Inspect(x.X, visit)
			}
			return false
		case *ast.Ident:
			if p.isProbe(x) {
				mentions = append(mentions, x)
			}
		}
		return true
	}
	ast.Inspect(p.file.AST, visit)
	for _, m := range mentions {
		if !owned[m] {
			p.report(m.Pos(), "probeForm", types.ExprString(m))
		}
	}
}

func (p *pass) isProbe(expr ast.Expr) bool {
	_, ok := p.member(p.file, expr, p.framework.path+"/probe", "Report")
	return ok
}

func (p *pass) probeStatement(ce *ast.CallExpr) bool {
	if len(ce.Args) != 3 || ce.Ellipsis.IsValid() {
		return false
	}
	name, ok := ce.Args[1].(*ast.BasicLit)
	if !ok || name.Kind != token.STRING {
		return false
	}
	if text, ok := stringValue(p.file, name); !ok || !probeName.MatchString(text) {
		return false
	}
	if inner, ok := ce.Args[0].(*ast.CallExpr); ok {
		if _, dead := p.member(p.file, inner.Fun, "context", "Background", "TODO"); dead {
			return false
		}
	}
	return !p.costly(ce.Args[0]) && !p.costly(ce.Args[2])
}

// costly reports whether an argument allocates, blocks, or hides work.
func (p *pass) costly(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			found = true
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				found = true
			}
			if _, lit := x.X.(*ast.CompositeLit); lit && x.Op == token.AND {
				found = true
			}
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok && id.Obj == nil && slices.Contains(allocating, id.Name) {
				if _, declared := p.file.Pkg.decls[id.Name]; !declared {
					found = true
				}
			}
		}
		return !found
	})
	return found
}
