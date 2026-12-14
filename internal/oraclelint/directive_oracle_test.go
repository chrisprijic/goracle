// This oracle owns oracle/no-oracle-disable's promise that a directive
// which another runner would honor to silence an oracle rule is reported,
// in every file the config reads, checked on the reports one lint of one
// rendered package gives. It owns rule_directive.go.
//
//	oraclelint.Lint(opts, ".") // → oracleDisable on the line of //nolint:oracle/owns
//	oraclelint.Lint(opts, ".") // → oracleDisable for a blanket //nolint, which silences every rule
//	oraclelint.Lint(opts, ".") // → nothing for //nolint:errcheck // oracle/owns explained
//	oraclelint.Lint(recommended, ".") // → nothing for a directive in a production file with no property
//
// Why is //nolint:errcheck // oracle/owns not reported? The list ends at
// its first space, so oracle/owns sits in the explanation, which silences
// nothing. The same name after lint:ignore's check list is a reason too.
//
// Two parts make the rule. The directive is a // comment that starts with
// //nolint (bare, with all, or with a comma list) or with //lint:ignore or
// //lint:file-ignore and a comma list of checks. A directive silences an
// oracle rule when it has no list, lists all, or lists a name that starts
// with oracle in any case. The file roles decide which files a config
// reads: strict reads every file, recommended reads oracle files, and
// production reads production files.
//
// The law (docs/lint.md, no-oracle-disable and configs): every silencing
// directive in a file the config reads is reported once, on its own line,
// and the message names that line. A block comment, a string, a comment
// that mentions a directive later in its text, and a list without an
// oracle name are not reported. A caller who breaks it hides a shortcut
// from every other oracle rule.
//
// The model reads the directive's form, the file's role, and the config.
// The driver renders one site per line, lints the package under the
// drawn config, and keeps the rule's reports.
//
// Spaced directives stay outside this grammar until their interpretation
// by the external linter is established.
package oraclelint_test

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type directiveFile struct {
	Role, Config int
	Sites        []directiveSite
}

type directiveSite struct{ Form, Place int }

// directiveForms are the comment spellings with whether each silences an
// oracle rule (docs/lint.md, no-oracle-disable).
var directiveForms = []struct {
	text     string
	silences bool
}{
	{"//nolint", true},
	{"//nolint // because", true},
	{"//nolint:all", true},
	{"//nolint:oracle", true},
	{"//nolint:oracle/owns", true},
	{"//nolint:Oracle/No-Disabled", true},
	{"//nolint:errcheck,oracle/owns", true},
	{"//nolint:errcheck,all // both", true},
	{"//lint:ignore oracle/owns reason", true},
	{"//lint:ignore SA1000,oracle reason", true},
	{"//lint:file-ignore ORACLE reason", true},
	{"//nolint:errcheck", false},
	{"//nolint:errcheck // oracle/owns explained", false},
	{"//nolint:errcheck//oracle", false},
	{"//nolintx", false},
	{"//lint:ignore SA1000 oracle named in the reason", false},
	{"//lint:ignoreoracle x", false},
	{"/* //nolint */", false},
	{"// see //nolint:oracle", false},
}

const (
	dirRoleOracle     = iota // an oracle-named test file
	dirRoleProduction        // a production file without a property
	dirRolePlain             // a plain test file
	dirRoleOwned             // a production file that declares a property
)

var dirConfigs = []string{"strict", "recommended", "production"}

// reads says whether a config reads a role (docs/lint.md, configs): a
// production file that declares a property is an oracle file as well.
func reads(config, role int) bool {
	switch dirConfigs[config] {
	case "recommended":
		return role == dirRoleOracle || role == dirRoleOwned
	case "production":
		return role == dirRoleProduction || role == dirRoleOwned
	}
	return true
}

func (h directiveFile) name() (string, string) {
	switch h.Role {
	case dirRoleProduction, dirRoleOwned:
		return "quota.go", "fixture"
	case dirRolePlain:
		return "quota_test.go", "fixture_test"
	}
	return "quota_oracle_test.go", "fixture_test"
}

// The header is five lines: the package clause, a blank, the import, a
// blank, and a declaration that keeps it used. Sites start on line 6.
func (h directiveFile) files() map[string]string {
	name, pkg := h.name()
	var b strings.Builder
	b.WriteString("package " + pkg + "\n\nimport \"github.com/chrisprijic/goracle\"\n\n")
	if h.Role == dirRoleOwned {
		b.WriteString("var _ = goracle.Property[int, int]{}\n")
	} else {
		b.WriteString("var _ goracle.Law\n")
	}
	for _, s := range h.Sites {
		text := directiveForms[s.Form].text
		switch s.Place {
		case 1:
			b.WriteString("var _ = 0 " + text + "\n")
		case 2:
			b.WriteString("var _ = " + strconv.Quote(text) + "\n")
		default:
			b.WriteString(text + "\n")
		}
	}
	return map[string]string{name: b.String()}
}

const dirFirstSite = 6

// expectDirectives: a silencing directive in a comment, in a file the
// config reads, is reported on its line, and the message names the line.
// A string holds no comment.
func expectDirectives(h directiveFile) goracle.Trace[reports] {
	rs := reports{}
	name, _ := h.name()
	if !reads(h.Config, h.Role) {
		return observed(rs)
	}
	for i, s := range h.Sites {
		if directiveForms[s.Form].silences && s.Place != 2 {
			line := dirFirstSite + i
			rs = append(rs, report{File: name, Line: line, ID: "oracleDisable", Arg: strconv.Itoa(line)})
		}
	}
	return observed(rs)
}

var lineInMessage = regexp.MustCompile(`on line (\d+)`)

func driveDirectives(h directiveFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{Config: dirConfigs[h.Config]}, func(d oraclelint.Diagnostic) (report, bool) {
		rep, ok := ofRule("no-oracle-disable", false)(d)
		if m := lineInMessage.FindStringSubmatch(d.Message); m != nil {
			rep.Arg = m[1]
		}
		return rep, ok
	})
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateDirectives(t *goracle.Tape) directiveFile {
	h := directiveFile{Role: t.Intn(4), Config: t.Intn(3), Sites: make([]directiveSite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = directiveSite{Form: t.Intn(len(directiveForms)), Place: t.Intn(3)}
	}
	return h
}

func directiveStates(h directiveFile, _, _ goracle.Trace[reports]) []string {
	var s []string
	if h.Role == dirRoleOwned && dirConfigs[h.Config] == "recommended" {
		s = append(s, "production oracle file")
	}
	for _, site := range h.Sites {
		switch silences := directiveForms[site.Form].silences; {
		case site.Place == 2:
		case silences && reads(h.Config, h.Role):
			s = append(s, "silencing directive")
		case silences:
			s = append(s, "unread file")
		default:
			s = append(s, "no directive")
		}
	}
	return s
}

// withSite appends a comment site of the given form after the drawn ones.
func withSite(form int, h directiveFile) directiveFile {
	h.Sites = append(h.Sites, directiveSite{Form: form, Place: h.Sites[0].Place % 2})
	return h
}

var directiveConstructed = []goracle.Construction[directiveFile]{
	{Name: "silenced", Enters: []string{"silencing directive"}, Build: func(h directiveFile) directiveFile {
		h.Config = 0
		return withSite(h.Sites[0].Form%11, h)
	}},
	{Name: "explained", Enters: []string{"no directive"}, Build: func(h directiveFile) directiveFile {
		return withSite(11+h.Sites[0].Form%(len(directiveForms)-11), h)
	}},
	{Name: "unread", Enters: []string{"unread file"}, Build: func(h directiveFile) directiveFile {
		h.Role, h.Config = dirRoleProduction, 1
		return withSite(h.Sites[0].Form%11, h)
	}},
	{Name: "owned production", Enters: []string{"production oracle file", "silencing directive"}, Build: func(h directiveFile) directiveFile {
		h.Role, h.Config = dirRoleOwned, 1
		return withSite(h.Sites[0].Form%11, h)
	}},
}

var noOracleDisableLaw = goracle.Property[directiveFile, reports]{
	ID: "lint.no-oracle-disable",
	Law: goracle.Law{Name: "outcome",
		Statement: "Every directive that would silence an oracle rule (//nolint with no list, all, or an oracle name, and //lint:ignore or //lint:file-ignore with an oracle check) is reported once on its line, naming the line, in every file the config reads. A block comment, a string, a later mention, and an explanation that names an oracle rule are not reported.",
		Authority: "docs/lint.md, no-oracle-disable and configs; upstream tests/no-oracle-disable-oracle.property.test.js at ef99779, which owns the ESLint directive grammar this rule ports.",
		Limits:    "Up to six sites in one file of one package. The forms are the documented ones; golangci-lint's parser is not consulted."},
	Owns:        []string{"rule_directive.go"},
	Generate:    generateDirectives,
	Runs:        100,
	Seeds:       []uint64{2026121307},
	States:      []string{"silencing directive", "no directive", "unread file", "production oracle file"},
	Constructed: directiveConstructed,
	Reached:     directiveStates,
	Model:       expectDirectives,
	Driver:      driveDirectives,
	Calibrations: []goracle.Calibration[directiveFile, reports]{
		{Name: "a report dropped from the rule's output", Case: "silenced", Law: "outcome", Corrupt: dropFirst},
		{Name: "a report on the next line", Case: "owned production", Law: "outcome", Corrupt: shiftLine},
		{Name: "a report for an explanation", Case: "explained", Law: "outcome", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
			spurious := report{File: "quota_oracle_test.go", Line: dirFirstSite, ID: "oracleDisable", Arg: strconv.Itoa(dirFirstSite)}
			return observed(append(slices.Clone(tr[0].Value), spurious))
		}},
	},
}

func TestNoOracleDisable(t *testing.T) { noOracleDisableLaw.Run(t) }
