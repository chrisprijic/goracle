// This oracle owns oracle/oracle-property-only's promise that an oracle
// file runs its generated histories only through goracle.Property, checked
// on the reports one lint of one rendered package gives. It owns
// rule_campaign.go.
//
//	oraclelint.Lint(opts, ".") // → rawCampaign `quick.Check` in an oracle file
//	oraclelint.Lint(opts, ".") // → rawFuzz `f.Fuzz` on a *testing.F
//	oraclelint.Lint(opts, ".") // → rawEvaluate `p.Evaluate` on a property
//	oraclelint.Lint(opts, ".") // → nothing for x.Fuzz on a value that is no *testing.F
//
// Why is goracle.RunCampaign reported in a project's oracle file but not in
// the framework's own tests? The framework's package tests the machinery,
// so none of its files is an oracle file, the way the upstream rule exempts
// its implementation modules from their own uses.
//
// Three parts make the rule. A raw campaign is a call of a property-testing
// entry point (testing/quick, rapid, gopter's prop) or of the framework's
// RunCampaign, through its import name. A raw fuzz target is Fuzz on a
// parameter typed *testing.F. A raw evaluation is Evaluate on a value the
// linter sees as a goracle.Property. The rule reads oracle files only.
//
// The law (docs/lint.md, oracle-property-only): in every oracle file a
// config reads, each such call is reported once at the call, naming the
// callee as written, and no other call is. A file that no config reads as
// an oracle file gets no report. When it breaks, a raw campaign reaches the
// states its law needs only where its seed draws them.
//
// The model reads the site kinds, the import names, the file's role, and
// the config. The driver renders one call per line in one function, lints
// the package, and keeps the rule's reports.
//
// Limits: a dot import of a campaign package and a campaign reached through
// a helper in another file are not generated; the rule does not follow them.
package oraclelint_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type campaignFile struct {
	Renamed      bool
	Role, Config int
	Sites        []int
}

// campaignSites are one-statement calls with the report each owes, where
// {quick} and {rapid} stand for the import names.
var campaignSites = []struct{ text, id, arg string }{
	{"{quick}.Check(fn, nil)", "rawCampaign", "{quick}.Check"},
	{"{quick}.CheckEqual(fn, fn, nil)", "rawCampaign", "{quick}.CheckEqual"},
	{"{rapid}.Check(t, fn)", "rawCampaign", "{rapid}.Check"},
	{"{rapid}.MakeCheck(fn)", "rawCampaign", "{rapid}.MakeCheck"},
	{"{rapid}.MakeFuzz(fn)", "rawCampaign", "{rapid}.MakeFuzz"},
	{"prop.ForAll(fn)", "rawCampaign", "prop.ForAll"},
	{"prop.ForAllNoShrink1(fn)", "rawCampaign", "prop.ForAllNoShrink1"},
	{`goracle.RunCampaign(t, "id", "u", nil, nil)`, "rawCampaign", "goracle.RunCampaign"},
	{"f.Fuzz(fn)", "rawFuzz", "f.Fuzz"},
	{"p.Evaluate(1)", "rawEvaluate", "p.Evaluate"},
	{"declared.Evaluate(1)", "rawEvaluate", "declared.Evaluate"},
	{"{quick}.Value(nil, nil)", "", ""},
	{"x.Check(fn)", "", ""},
	{"x.Fuzz(fn)", "", ""},
	{"x.Evaluate(1)", "", ""},
	{`{rapid}.Draw(t, "x")`, "", ""},
	{"Check(fn)", "", ""},
	{`t.Run("x", nil)`, "", ""},
}

const (
	campRoleOracle    = iota // an oracle-named test file
	campRolePlain            // a plain test file with no property literal
	campRoleDeclared         // a plain test file with a property literal
	campRoleFramework        // the framework's own package
)

func (h campaignFile) names() (quick, rapid string) {
	if h.Renamed {
		return "qc", "rp"
	}
	return "quick", "rapid"
}

func (h campaignFile) spell(text string) string {
	quick, rapid := h.names()
	return strings.NewReplacer("{quick}", quick, "{rapid}", rapid).Replace(text)
}

func (h campaignFile) module() string {
	if h.Role == campRoleFramework {
		return "github.com/chrisprijic/goracle"
	}
	return "fixture"
}

func (h campaignFile) file() string {
	if h.Role == campRoleOracle || h.Role == campRoleFramework {
		return "quota_oracle_test.go"
	}
	return "quota_test.go"
}

// campaignHeader ends with the line that opens the function; sites follow
// one per line.
func (h campaignFile) files() map[string]string {
	quick, rapid := h.names()
	var b strings.Builder
	fmt.Fprintf(&b, `package fixture_test

import (
	"testing"
	%s "testing/quick"
	%s "pgregory.net/rapid"

	"github.com/chrisprijic/goracle"
	"github.com/leanovate/gopter/prop"
)

type fake struct{}

var x fake

var declared goracle.Property[int, int]

func Check(any) {}

func fn() {}

func sites(f *testing.F, t *testing.T, p goracle.Property[int, int]) {
`, quick, rapid)
	for _, s := range h.Sites {
		b.WriteString("\t" + h.spell(campaignSites[s].text) + "\n")
	}
	b.WriteString("}\n")
	if h.Role == campRoleDeclared {
		b.WriteString("\nvar _ = goracle.Property[int, int]{}\n")
	}
	return map[string]string{h.file(): b.String()}
}

const campFirstSite = 23

var campConfigs = []string{"strict", "recommended", "production"}

// oracleFileRead: an oracle file is named *_oracle_test.go or declares a
// Property literal, never in the framework's package; strict and
// recommended read oracle files, production does not (docs/lint.md).
func (h campaignFile) oracleFileRead() bool {
	oracle := h.Role == campRoleOracle || h.Role == campRoleDeclared
	return oracle && campConfigs[h.Config] != "production"
}

func expectCampaigns(h campaignFile) goracle.Trace[reports] {
	rs := reports{}
	if !h.oracleFileRead() {
		return observed(rs)
	}
	for i, s := range h.Sites {
		if site := campaignSites[s]; site.id != "" {
			rs = append(rs, report{File: h.file(), Line: campFirstSite + i, ID: site.id, Arg: h.spell(site.arg)})
		}
	}
	return observed(rs)
}

func driveCampaigns(h campaignFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture(h.module(), h.files(), oraclelint.Options{Config: campConfigs[h.Config]}, ofRule("oracle-property-only", true))
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateCampaigns(t *goracle.Tape) campaignFile {
	h := campaignFile{Renamed: t.Bool(), Role: t.Intn(4), Config: t.Intn(3), Sites: make([]int, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = t.Intn(len(campaignSites))
	}
	return h
}

func campaignStates(h campaignFile, _, want goracle.Trace[reports]) []string {
	var s []string
	for _, r := range want[0].Value {
		s = append(s, r.ID)
	}
	switch {
	case h.Role == campRoleFramework:
		s = append(s, "framework package")
	case h.Role == campRoleDeclared && h.oracleFileRead():
		s = append(s, "declared oracle file")
	}
	return s
}

func withCall(site int) func(campaignFile) campaignFile {
	return func(h campaignFile) campaignFile {
		h.Role, h.Config = h.Role%3, h.Config%2
		if h.Role == campRolePlain {
			h.Role = campRoleDeclared
		}
		h.Sites = append(h.Sites, site)
		return h
	}
}

var campaignConstructed = []goracle.Construction[campaignFile]{
	{Name: "raw campaign", Enters: []string{"rawCampaign"}, Build: withCall(7)},
	{Name: "raw fuzz", Enters: []string{"rawFuzz"}, Build: withCall(8)},
	{Name: "raw evaluate", Enters: []string{"rawEvaluate"}, Build: withCall(10)},
	{Name: "declared", Enters: []string{"declared oracle file", "rawCampaign"}, Build: func(h campaignFile) campaignFile {
		h.Role, h.Config = campRoleDeclared, h.Config%2
		h.Sites = append(h.Sites, 0)
		return h
	}},
	{Name: "framework", Enters: []string{"framework package"}, Build: func(h campaignFile) campaignFile {
		h.Role = campRoleFramework
		h.Sites = append(h.Sites, 7)
		return h
	}},
}

var oraclePropertyOnlyLaw = goracle.Property[campaignFile, reports]{
	ID: "lint.oracle-property-only",
	Law: goracle.Law{Name: "outcome",
		Statement: "In every oracle file a config reads, each raw campaign (testing/quick, rapid, gopter prop, goracle.RunCampaign), raw fuzz target (Fuzz on a *testing.F), and raw evaluation (Evaluate on a goracle.Property) is reported once at the call, naming the callee as written, and no other call is. The framework's own package and files no config reads as oracle files get no report.",
		Authority: "docs/lint.md, oracle-property-only and file roles; upstream tests/oracle-property-only-oracle.property.test.js at ef99779 for the implementation-module exemption.",
		Limits:    "Up to six calls in one function of one file. Dot imports and helpers in other files are not generated."},
	Owns:        []string{"rule_campaign.go"},
	Generate:    generateCampaigns,
	Runs:        100,
	Seeds:       []uint64{2026121308},
	States:      []string{"rawCampaign", "rawFuzz", "rawEvaluate", "declared oracle file", "framework package"},
	Constructed: campaignConstructed,
	Reached:     campaignStates,
	Model:       expectCampaigns,
	Driver:      driveCampaigns,
	Calibrations: []goracle.Calibration[campaignFile, reports]{
		{Name: "a report dropped from the rule's output", Case: "raw evaluate", Law: "outcome", Corrupt: dropFirst},
		{Name: "a report on the next line", Case: "raw fuzz", Law: "outcome", Corrupt: shiftLine},
		{Name: "a report in the framework's package", Case: "framework", Law: "outcome", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
			return observed(reports{{File: "quota_oracle_test.go", Line: campFirstSite, ID: "rawCampaign", Arg: "goracle.RunCampaign"}})
		}},
	},
}

func TestOraclePropertyOnly(t *testing.T) { oraclePropertyOnlyLaw.Run(t) }
