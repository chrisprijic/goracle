// This oracle owns oracle/probe-form's promise that a state probe in
// production code has the one cheap form, and that every other mention of
// goracle.Probe is reported, checked on the reports one lint of one
// rendered package gives. It owns rule_probe.go.
//
//	oraclelint.Lint(opts, ".") // → nothing for goracle.Probe(ctx, "quota#exhausted", n == 0)
//	oraclelint.Lint(opts, ".") // → probeForm `goracle.Probe` for context.Background() as the context
//	oraclelint.Lint(opts, ".") // → probeForm for <-ch, new, make, append, &T{}, or a func literal in an argument
//	oraclelint.Lint(opts, ".") // → nothing for the same near miss in a _test.go file
//
// Why is a constant name refused when its value has the right form? Go
// evaluates every argument before Probe returns, and the form keeps the
// probe one literal statement that a reader and the gap check can see in
// place: the name is a string literal, not a value bound elsewhere.
//
// Two parts make the rule. The form is one expression statement calling
// Probe, through any import name or a dot import, with exactly three
// arguments: a context that is not context.Background() or context.TODO(),
// a string literal package#state, and a condition. The context and the
// condition may hold calls but no func literal, channel receive, new, make,
// append, or &T{}. Every other mention of Probe is reported where it is
// written.
//
// The law (docs/lint.md, probe-form and configs): in every production file
// that strict or production reads, each mention of Probe outside a legal
// probe statement is reported once, and a legal probe draws nothing. Test
// files and the recommended config get no report. A caller who breaks it
// ships a probe that costs work when no oracle runs.
//
// The model reads each site's kind, the import spelling, the file's role,
// and the config. The census lints every kind once in each spelling; the
// generated campaign mixes kinds. The driver renders one site per line in
// one function and keeps the rule's reports.
//
// Limits: a package-level function that shadows append, make, or new is not
// generated. The package part of a name is not compared with the package
// clause, as the rule documents.
package oraclelint_test

import (
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type probeFile struct {
	Spelling, Role, Config int
	Sites                  []int
}

// probeSites are the statements, with {P} for Probe as the import spells
// it, and the number of mentions each must draw.
var probeSites = []struct {
	text  string
	count int
}{
	{`{P}(ctx, "quota#exhausted", n == 0)`, 0},
	{`{P}(ctx, "quota#a.b-c", ok(n))`, 0},
	{"{P}(ctx, `quota#raw`, n > 1)", 0},
	{`{P}(context.WithValue(ctx, key, 1), "quota#x", true)`, 0},
	{`{P}((ctx), "q_2#X9", (s[0] == 1))`, 0},
	{`{P}(ctx, "Quota#x", true)`, 1},
	{`{P}(ctx, "quota", true)`, 1},
	{`{P}(ctx, "quota#1x", true)`, 1},
	{`{P}(ctx, probeName, true)`, 1},
	{`{P}(context.Background(), "quota#x", true)`, 1},
	{`{P}(context.TODO(), "quota#x", true)`, 1},
	{`{P}(ctx, "quota#x", func() bool { return true }())`, 1},
	{`{P}(ctx, "quota#x", <-ch)`, 1},
	{`{P}(ctx, "quota#x", new(int) != nil)`, 1},
	{`{P}(ctx, "quota#x", len(make([]int, n)) > 0)`, 1},
	{`{P}(ctx, "quota#x", len(append(s, 1)) > 0)`, 1},
	{`{P}(ctx, "quota#x", &box{} != nil)`, 1},
	{`{P}(func() context.Context { return ctx }(), "quota#x", true)`, 1},
	{`{P}(ctx, "quota#x")`, 1},
	{`{P}(ctx, "quota#x", true, true)`, 1},
	{`{P}(flags...)`, 1},
	{`f := {P}; _ = f`, 1},
	{`_ = {P}`, 1},
	{`defer {P}(ctx, "quota#x", true)`, 1},
	{`go {P}(ctx, "quota#x", true)`, 1},
	{`{P}(ctx, "quota#x", use({P}))`, 1},
	{`{P}(ctx, "quota#x", use({P}), 1)`, 2},
}

var probeSpellings = []struct{ spec, name string }{
	{`"github.com/chrisprijic/goracle"`, "goracle.Probe"},
	{`g "github.com/chrisprijic/goracle"`, "g.Probe"},
	{`. "github.com/chrisprijic/goracle"`, "Probe"},
}

const (
	probeRoleProduction = iota
	probeRoleOwned      // a production file that also declares a property
	probeRoleTest
)

var probeConfigs = []string{"strict", "production", "recommended"}

const probeFirstSite = 20

func (h probeFile) file() string {
	if h.Role == probeRoleTest {
		return "quota_test.go"
	}
	return "quota.go"
}

func (h probeFile) files() map[string]string {
	var b strings.Builder
	b.WriteString("package fixture\n\nimport (\n\t\"context\"\n\n\t" + probeSpellings[h.Spelling].spec + "\n)\n\n")
	b.WriteString("type box struct{}\n\nconst probeName = \"quota#x\"\n\nvar key any\n\n")
	b.WriteString("func ok(int) bool { return true }\n\nfunc use(any) bool { return true }\n\n")
	b.WriteString("func work(ctx context.Context, n int, ch chan bool, s []int, flags []any) {\n")
	name := probeSpellings[h.Spelling].name
	for _, s := range h.Sites {
		b.WriteString("\t" + strings.ReplaceAll(probeSites[s].text, "{P}", name) + "\n")
	}
	b.WriteString("}\n")
	if h.Role == probeRoleOwned {
		b.WriteString("\nvar _ = " + strings.TrimSuffix(name, "Probe") + "Property[int, int]{}\n")
	}
	return map[string]string{h.file(): b.String()}
}

// expectProbes: a production file read by strict or production reports
// each mention outside a legal statement; nothing else is reported
// (docs/lint.md, probe-form; configs).
func expectProbes(h probeFile) goracle.Trace[reports] {
	rs := reports{}
	if h.Role == probeRoleTest || probeConfigs[h.Config] == "recommended" {
		return observed(rs)
	}
	for i, s := range h.Sites {
		for range probeSites[s].count {
			rs = append(rs, report{File: h.file(), Line: probeFirstSite + i, ID: "probeForm", Arg: probeSpellings[h.Spelling].name})
		}
	}
	return observed(rs)
}

func driveProbes(h probeFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{Config: probeConfigs[h.Config]}, ofRule("probe-form", true))
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func everySite() []int {
	all := make([]int, len(probeSites))
	for i := range all {
		all[i] = i
	}
	return all
}

func probeCalibrations(hit string) []goracle.Calibration[probeFile, reports] {
	return []goracle.Calibration[probeFile, reports]{
		{Name: "a report on a neighboring line", Case: hit, Law: "probe-form reports", Corrupt: shiftLine},
		{Name: "a missing report", Case: hit, Law: "probe-form reports", Corrupt: dropFirst},
	}
}

var probeLaw = goracle.Law{Name: "probe-form reports",
	Statement: "In every production file that strict or production reads, each mention of goracle.Probe outside a legal probe statement is reported once on its line, naming the mention, and a legal probe draws nothing. Test files and the recommended config get no report.",
	Authority: "docs/lint.md, probe-form and configs; the rule's documented form; upstream tests/probe-form-oracle.property.test.js at ef99779.",
	Limits:    "Sites in one function of one file. Shadowed builtins are not generated."}

// The census gives every kind once in every spelling, then the same file
// as a test file, under recommended, and as a production oracle file.
var probeCensus = goracle.Property[probeFile, reports]{
	ID:   "lint.probe-form.census",
	Law:  probeLaw,
	Owns: []string{"rule_probe.go"},
	Cases: []goracle.Case[probeFile]{
		{Name: "census, import", History: probeFile{Sites: everySite()}},
		{Name: "census, renamed import", History: probeFile{Spelling: 1, Sites: everySite()}},
		{Name: "census, dot import", History: probeFile{Spelling: 2, Config: 1, Sites: everySite()}},
		{Name: "census, production oracle file", History: probeFile{Role: probeRoleOwned, Config: 1, Sites: everySite()}},
		{Name: "census, test file", History: probeFile{Role: probeRoleTest, Sites: everySite()}},
		{Name: "census, recommended", History: probeFile{Config: 2, Sites: everySite()}},
	},
	Model:        expectProbes,
	Driver:       driveProbes,
	Calibrations: probeCalibrations("census, import"),
}

func generateProbes(t *goracle.Tape) probeFile {
	h := probeFile{Spelling: t.Intn(3), Role: t.Intn(3), Config: t.Intn(3), Sites: make([]int, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = t.Intn(len(probeSites))
	}
	return h
}

func probeStates(h probeFile, _, want goracle.Trace[reports]) []string {
	var s []string
	read := h.Role != probeRoleTest && probeConfigs[h.Config] != "recommended"
	for _, i := range h.Sites {
		switch c := probeSites[i].count; {
		case !read:
			s = append(s, "unread file")
		case c == 0:
			s = append(s, "legal probe")
		case c == 2:
			s = append(s, "two mentions")
		default:
			s = append(s, "near miss")
		}
	}
	if read && h.Spelling == 2 && len(want[0].Value) > 0 {
		s = append(s, "dot import")
	}
	return s
}

func probeWith(site int) func(probeFile) probeFile {
	return func(h probeFile) probeFile {
		h.Role, h.Config = h.Role%2, h.Config%2
		h.Sites = append(h.Sites, site)
		return h
	}
}

var probeConstructed = []goracle.Construction[probeFile]{
	{Name: "legal", Enters: []string{"legal probe"}, Build: probeWith(0)},
	{Name: "near miss", Enters: []string{"near miss"}, Build: probeWith(9)},
	{Name: "two mentions", Enters: []string{"two mentions"}, Build: probeWith(26)},
	{Name: "dot import", Enters: []string{"dot import", "near miss"}, Build: func(h probeFile) probeFile {
		h = probeWith(21)(h)
		h.Spelling = 2
		return h
	}},
	{Name: "unread", Enters: []string{"unread file"}, Build: func(h probeFile) probeFile {
		h.Role = probeRoleTest
		h.Sites = append(h.Sites, 12)
		return h
	}},
}

var probeCampaign = goracle.Property[probeFile, reports]{
	ID:           "lint.probe-form",
	Law:          probeLaw,
	Owns:         []string{"rule_probe.go"},
	Generate:     generateProbes,
	Runs:         100,
	Seeds:        []uint64{2026121309},
	States:       []string{"legal probe", "near miss", "two mentions", "dot import", "unread file"},
	Constructed:  probeConstructed,
	Reached:      probeStates,
	Model:        expectProbes,
	Driver:       driveProbes,
	Calibrations: probeCalibrations("two mentions"),
}

func TestProbeFormCensus(t *testing.T) { probeCensus.Run(t) }
func TestProbeForm(t *testing.T)       { probeCampaign.Run(t) }
