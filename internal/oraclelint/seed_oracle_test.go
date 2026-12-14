// This oracle owns the seed promises of oracle/replayable-seed and
// oracle/no-disabled: a seed that no replay can select is reported, and so
// is a generated property that checks at most one random history, checked
// on the reports one lint of one rendered oracle file gives. It owns
// rule_model.go#checkReplayableSeed and rule_disabled.go#checkNoDisabled.
//
//	oraclelint.Lint(opts, ".") // → nothing for Seeds: []uint64{7}
//	oraclelint.Lint(opts, ".") // → ambientSeed `time.Now()` for Seeds: []uint64{uint64(time.Now().UnixNano())}
//	oraclelint.Lint(opts, ".") // → ambientSeed `time.Now()` through `clockSeed` for goracle.FixedSeed(clockSeed())
//	oraclelint.Lint(opts, ".") // → singleRun for Generate with Runs: 1, whatever the seed
//
// Why is rand.New(rand.NewPCG(1, 2)).Uint64() accepted as a seed when
// rand.Uint64() is not? The first draws from a generator built from fixed
// numbers, so two runs agree; the second reads the process's ambient
// source, so no replay variable can select it.
//
// Two parts make the rules. A seed is an element of a property's Seeds,
// read through a variable or the body of the function that returns the
// list, or the argument of goracle.FixedSeed. It is ambient when it calls a
// clock, a timer, a top-level math/rand function other than a constructor,
// or crypto/rand, directly or through a function of the package. A run
// budget is a Runs value that a literal or constant fixes.
//
// The laws (docs/lint.md, replayable-seed and no-disabled): ambientSeed is
// reported once per ambient seed, at the seed, naming the read and the
// function it happens in; singleRun is reported at Runs exactly when a
// property with Generate fixes Runs at 0 or 1. Unlike the upstream rule, a
// literal seed does not excuse one run: Cases carry known histories here.
//
// The model reads each site's form, seed, budget, and whether it generates.
// The census lints every seed in every form; the campaign mixes them. The
// driver renders one site per line and keeps both rules' reports.
//
// Limits: negative Runs, a seed passed through a parameter, and methods
// that read the clock are not generated; the rules do not follow methods.
package oraclelint_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type seedFile struct{ Sites []seedSite }

type seedSite struct {
	Form, Seed, Runs int
	Generate         bool
}

const (
	seedLiteral  = iota // Seeds: []uint64{seed}
	seedVariable        // Seeds: a variable that holds the list
	seedHelper          // Seeds: a call of a function that returns the list
	seedFixed           // goracle.FixedSeed(seed)
)

// seedExprs are the seed spellings with the read the rule must name, and
// the function it happens in.
var seedExprs = []struct{ text, read, through string }{
	{"7", "", ""},
	{"fixedSeed", "", ""},
	{"mutableSeed", "", ""},
	{"pureSeed()", "", ""},
	{"rand.New(rand.NewPCG(1, 2)).Uint64()", "", ""},
	{"uint64(time.Now().UnixNano())", "time.Now()", ""},
	{"uint64(time.Since(epoch))", "time.Since()", ""},
	{"rand.Uint64()", "rand.Uint64()", ""},
	{"uint64(mrand.Int63())", "mrand.Int63()", ""},
	{"uint64(len(crand.Text()))", "crand.Text()", ""},
	{"clockSeed()", "time.Now()", "clockSeed"},
}

// seedRuns are the Runs spellings with the fixed value, or -1 when the
// rule cannot read one (absent or a variable).
var seedRuns = []struct {
	text  string
	value int
}{
	{"", -1}, {"Runs: 0", 0}, {"Runs: 1", 1}, {"Runs: oneRun", 1}, {"Runs: (1)", 1},
	{"Runs: 100", 100}, {"Runs: manyRuns", 100}, {"Runs: runCount", -1},
}

const seedHeader = `package fixture_test

import (
	crand "crypto/rand"
	mrand "math/rand"
	"math/rand/v2"
	"time"

	"github.com/chrisprijic/goracle"
)

const fixedSeed = 7

const oneRun, manyRuns = 1, 100

var mutableSeed uint64 = 7

var runCount = 1

var epoch time.Time

func clockSeed() uint64 { return uint64(time.Now().Unix()) }

func pureSeed() uint64 { return 7 }

func gen(*goracle.Tape) int { return 0 }
`

var seedFirstSite = strings.Count(seedHeader, "\n") + 1

func (s seedSite) line(i int) string {
	seed := seedExprs[s.Seed].text
	if s.Form == seedFixed {
		return "var _ = goracle.FixedSeed(" + seed + ")"
	}
	n := strconv.Itoa(i)
	fields := []string{`ID: "p` + n + `"`}
	prefix := ""
	switch s.Form {
	case seedLiteral:
		fields = append(fields, "Seeds: []uint64{"+seed+"}")
	case seedVariable:
		prefix = "var seeds" + n + " = []uint64{" + seed + "}; "
		fields = append(fields, "Seeds: seeds"+n)
	case seedHelper:
		prefix = "func seedList" + n + "() []uint64 { return []uint64{" + seed + "} }; "
		fields = append(fields, "Seeds: seedList"+n+"()")
	}
	if s.Generate {
		fields = append(fields, "Generate: gen")
	}
	if r := seedRuns[s.Runs].text; r != "" {
		fields = append(fields, r)
	}
	return prefix + "var _ = goracle.Property[int, int]{" + strings.Join(fields, ", ") + "}"
}

func (h seedFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(seedHeader)
	for i, s := range h.Sites {
		b.WriteString(s.line(i) + "\n")
	}
	return map[string]string{"quota_oracle_test.go": b.String()}
}

// expectSeeds: an ambient seed is reported with its read and, when the read
// happens in another function, that function; the list helper is that
// function when the seed reads directly. A fixed Runs of at most one under
// Generate is reported with its value (docs/lint.md).
func expectSeeds(h seedFile) goracle.Trace[reports] {
	rs := reports{}
	for i, s := range h.Sites {
		at := report{File: "quota_oracle_test.go", Line: seedFirstSite + i}
		if e := seedExprs[s.Seed]; e.read != "" {
			through := e.through
			if through == "" && s.Form == seedHelper {
				through = "seedList" + strconv.Itoa(i)
			}
			at.ID, at.Arg = "ambientSeed", e.read
			if through != "" {
				at.Arg += " through " + through
			}
			rs = append(rs, at)
		}
		if v := seedRuns[s.Runs].value; s.Form != seedFixed && s.Generate && v >= 0 && v <= 1 {
			at.ID, at.Arg = "singleRun", strconv.Itoa(v)
			rs = append(rs, at)
		}
	}
	return observed(rs)
}

var (
	seedRead = regexp.MustCompile("comes from `([^`]*)`(?: through `([^`]*)`)?")
	runsOf   = regexp.MustCompile(`Runs of (-?\d+)`)
)

func seedReport(d oraclelint.Diagnostic) (report, bool) {
	r := report{File: d.File, Line: d.Line, ID: d.ID}
	switch d.ID {
	case "ambientSeed":
		if m := seedRead.FindStringSubmatch(d.Message); m != nil {
			r.Arg = m[1]
			if m[2] != "" {
				r.Arg += " through " + m[2]
			}
		}
		return r, true
	case "singleRun":
		if m := runsOf.FindStringSubmatch(d.Message); m != nil {
			r.Arg = m[1]
		}
		return r, true
	}
	return r, false
}

func driveSeeds(h seedFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, seedReport)
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

var seedLaw = goracle.Law{Name: "reports",
	Statement: "Every seed computed from a clock or ambient randomness, in Seeds or as the argument of goracle.FixedSeed, directly or through a package function, is reported once as ambientSeed naming the read; every property with Generate whose Runs a literal or constant fixes at 0 or 1 is reported once as singleRun. Nothing else is reported by these two messages.",
	Authority: "docs/lint.md, replayable-seed and no-disabled; upstream tests/fixed-seed-oracle.property.test.js at ef99779, whose witness exemption this port drops by design (docs/lint.md, differences).",
	Limits:    "Seeds and budgets are literals, constants, variables, package functions, clocks, and ambient sources. Negative Runs, parameters, and methods are not generated."}

// censusSites gives every seed in every form, and every budget with and
// without Generate.
func censusSites(form int) []seedSite {
	var sites []seedSite
	if form < 0 {
		for runs := range seedRuns {
			sites = append(sites, seedSite{Runs: runs, Generate: true}, seedSite{Runs: runs})
		}
		return sites
	}
	for seed := range seedExprs {
		sites = append(sites, seedSite{Form: form, Seed: seed, Runs: seed % len(seedRuns), Generate: seed%2 == 0})
	}
	return sites
}

var seedCalibrations = []goracle.Calibration[seedFile, reports]{
	{Name: "a report dropped from the rule's output", Law: "reports", Corrupt: dropFirst},
	{Name: "a report under the other message", Law: "reports", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
		rs := append(reports{}, tr[0].Value...)
		for i := range rs {
			rs[i].ID = map[string]string{"ambientSeed": "singleRun", "singleRun": "ambientSeed"}[rs[i].ID]
		}
		return observed(rs)
	}},
}

var seedCensus = goracle.Property[seedFile, reports]{
	ID:   "lint.fixed-seed.census",
	Law:  seedLaw,
	Owns: []string{"rule_model.go#checkReplayableSeed", "rule_disabled.go#checkNoDisabled"},
	Cases: []goracle.Case[seedFile]{
		{Name: "census: literal list", History: seedFile{Sites: censusSites(seedLiteral)}},
		{Name: "census: variable list", History: seedFile{Sites: censusSites(seedVariable)}},
		{Name: "census: helper list", History: seedFile{Sites: censusSites(seedHelper)}},
		{Name: "census: FixedSeed", History: seedFile{Sites: censusSites(seedFixed)}},
		{Name: "census: budgets", History: seedFile{Sites: censusSites(-1)}},
	},
	Model:        expectSeeds,
	Driver:       driveSeeds,
	Calibrations: seedCalibrations,
}

func generateSeeds(t *goracle.Tape) seedFile {
	h := seedFile{Sites: make([]seedSite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = seedSite{Form: t.Intn(4), Seed: t.Intn(len(seedExprs)), Runs: t.Intn(len(seedRuns)), Generate: t.Bool()}
	}
	return h
}

func seedStates(_ seedFile, _, want goracle.Trace[reports]) []string {
	var s []string
	for _, r := range want[0].Value {
		s = append(s, r.ID)
		if strings.Contains(r.Arg, " through ") {
			s = append(s, "read through a function")
		}
	}
	return s
}

func seedWith(site seedSite) func(seedFile) seedFile {
	return func(h seedFile) seedFile {
		h.Sites = append(h.Sites, site)
		return h
	}
}

var seedCampaign = goracle.Property[seedFile, reports]{
	ID:       "lint.fixed-seed",
	Law:      seedLaw,
	Owns:     []string{"rule_model.go#checkReplayableSeed", "rule_disabled.go#checkNoDisabled"},
	Generate: generateSeeds,
	Runs:     100,
	Seeds:    []uint64{2026121310},
	States:   []string{"ambientSeed", "singleRun", "read through a function"},
	Constructed: []goracle.Construction[seedFile]{
		{Name: "clock seed", Enters: []string{"ambientSeed"}, Build: seedWith(seedSite{Form: seedLiteral, Seed: 5})},
		{Name: "one run", Enters: []string{"singleRun"}, Build: seedWith(seedSite{Seed: 1, Runs: 3, Generate: true})},
		{Name: "helper clock", Enters: []string{"ambientSeed", "read through a function"}, Build: seedWith(seedSite{Form: seedFixed, Seed: 10})},
	},
	Reached:      seedStates,
	Model:        expectSeeds,
	Driver:       driveSeeds,
	Calibrations: seedCalibrations,
}

func TestFixedSeedCensus(t *testing.T) { seedCensus.Run(t) }
func TestFixedSeed(t *testing.T)       { seedCampaign.Run(t) }
