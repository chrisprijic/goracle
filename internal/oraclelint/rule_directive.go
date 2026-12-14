package oraclelint

import (
	"strings"
)

// noOracleDisableRule: oracle rules cannot be disabled inline. goracle lint
// honors no directive, so this rule reports each directive that another
// runner would honor to silence an oracle rule: //nolint with no list or
// with all, //nolint:<names>, and staticcheck's //lint:ignore and
// //lint:file-ignore, when a name starts with "oracle". The report sits on
// the directive and names its line.
var noOracleDisableRule = &rule{
	name:  "no-oracle-disable",
	scope: oracleFile | productionFile | testFile,
	messages: map[string]string{
		"oracleDisable": "The directive on line %d would silence an oracle rule, which cannot be disabled inline. Fix the shortcut the rule reports, or change the rule.",
	},
	check: checkNoOracleDisable,
}

func checkNoOracleDisable(p *pass) {
	for _, group := range p.file.AST.Comments {
		for _, c := range group.List {
			if silencesOracle(c.Text) {
				p.report(c.Pos(), "oracleDisable", p.fset.Position(c.Pos()).Line)
			}
		}
	}
}

// silencesOracle reports whether a comment is a directive that silences
// every rule or names an oracle rule.
func silencesOracle(text string) bool {
	if rest, ok := strings.CutPrefix(text, "//nolint"); ok {
		if rest == "" || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "//") {
			return true
		}
		list, ok := strings.CutPrefix(rest, ":")
		if !ok {
			return false
		}
		list, _, _ = strings.Cut(list, " ")
		list, _, _ = strings.Cut(list, "//")
		for _, name := range strings.Split(list, ",") {
			if name = strings.TrimSpace(name); name == "all" || strings.HasPrefix(strings.ToLower(name), "oracle") {
				return true
			}
		}
		return false
	}
	for _, prefix := range []string{"//lint:ignore ", "//lint:file-ignore "} {
		if rest, ok := strings.CutPrefix(text, prefix); ok {
			checks, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
			for _, name := range strings.Split(checks, ",") {
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "oracle") {
					return true
				}
			}
		}
	}
	return false
}
