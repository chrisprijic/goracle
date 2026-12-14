// This oracle owns the replay promises of oracle/no-disabled and
// oracle/replayable-seed: a run count is a budget only on a generated
// goracle.Property, so a record of a finite replay is output data, and the
// replay variables are read and set only as the framework shares them,
// checked on the reports one lint of one rendered package gives. It owns
// rule_disabled.go#checkNoDisabled and rule_model.go#checkReplayableSeed.
//
//	oraclelint.Lint(opts, ".") // → singleRun for a Property with Generate and Runs: 1
//	oraclelint.Lint(opts, ".") // → nothing for witness{Runs: 1}, a record of one completed history
//	oraclelint.Lint(opts, ".") // → replayVariable `MY_SEED` for os.Getenv("MY_SEED")
//	oraclelint.Lint(opts, ".") // → sharedWrite `t.Setenv` for t.Setenv("ORACLE_SEED", "1")
//
// Why is goracle.Parameters{Runs: 1} not reported when it names the same
// field as a property's budget? It is the parameters of one campaign as
// RunConfig reports them, data the framework hands out, not a budget the
// oracle author fixed. Only a Property literal that generates histories
// spends Runs on random draws.
//
// Two parts make the rules. The budget is the Runs field of a composite
// literal whose type is goracle.Property, through an alias or behind &,
// that also sets Generate. The replay variables are PREFIX_SEED,
// PREFIX_PATH, PREFIX_PROPERTY, PREFIX_UNIT, and ORACLE_REPLAY, where
// PREFIX is the configured prefix; PREFIX_RUNS_MULTIPLIER is set only on a
// command line too.
//
// The laws (docs/lint.md, no-disabled and replayable-seed): singleRun is
// reported exactly for a generated Property whose Runs a literal or
// constant fixes at 0 or 1, in an oracle file; a read of a name ending in
// _SEED, _PATH, _PROPERTY, _UNIT, _REPLAY, or _RUNS that is not shared is
// reported as replayVariable; a write of a shared variable or the runs
// multiplier is reported as sharedWrite. Nothing else is.
//
// The model reads each site's holder, budget, and name. The driver renders
// one site per line, lints under the drawn prefix, and keeps the three
// messages.
//
// Limits: a Property literal whose type a slice elides is not generated;
// the rules do not read it (see the lint table). Names built at run time
// are not generated.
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

type replayFile struct {
	Plain bool
	Sites []replaySite
}

type replaySite struct {
	Holder, Runs int
	Generate     bool
}

// replayHolders are the literal types that can carry a Runs field. The
// first three are a goracle.Property.
var replayHolders = []string{"goracle.Property[int, int]", "prop", "&goracle.Property[int, int]",
	"witness", "goracle.Parameters", "struct{ Generate any; Runs int }", "map[string]any"}

var replayRuns = []struct {
	text  string
	value int
}{{"0", 0}, {"1", 1}, {"oneRun", 1}, {"2", 2}, {"100", 100}}

func (s replaySite) property() bool { return s.Holder < 3 }

func (s replaySite) line() string {
	runs := replayRuns[s.Runs].text
	if replayHolders[s.Holder] == "map[string]any" {
		body := `"Runs": ` + runs
		if s.Generate {
			body = `"Generate": gen, ` + body
		}
		return "var _ = map[string]any{" + body + "}"
	}
	body := "Runs: " + runs
	if s.Generate {
		body = "Generate: gen, " + body
	}
	return "var _ = " + replayHolders[s.Holder] + "{" + body + "}"
}

const replayHeader = `package fixture_test

import "github.com/chrisprijic/goracle"

type prop = goracle.Property[int, int]

type witness struct {
	Generate any
	Runs     int
}

const oneRun = 1

func gen(*goracle.Tape) int { return 0 }
`

var replayFirstSite = strings.Count(replayHeader, "\n") + 1

func (h replayFile) name() string {
	if h.Plain {
		return "witness_test.go"
	}
	return "witness_oracle_test.go"
}

func (h replayFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(replayHeader)
	for _, s := range h.Sites {
		b.WriteString(s.line() + "\n")
	}
	return map[string]string{h.name(): b.String()}
}

// expectBudgets: an oracle file is named *_oracle_test.go or declares a
// Property literal; in one, a generated Property with Runs at most one is
// reported with its value (docs/lint.md, no-disabled).
func expectBudgets(h replayFile) goracle.Trace[reports] {
	rs := reports{}
	if h.Plain && !slices.ContainsFunc(h.Sites, replaySite.property) {
		return observed(rs)
	}
	for i, s := range h.Sites {
		if v := replayRuns[s.Runs].value; s.property() && s.Generate && v <= 1 {
			rs = append(rs, report{File: h.name(), Line: replayFirstSite + i, ID: "singleRun", Arg: strconv.Itoa(v)})
		}
	}
	return observed(rs)
}

var budgetValue = regexp.MustCompile(`Runs of (-?\d+)`)

func driveBudgets(h replayFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, func(d oraclelint.Diagnostic) (report, bool) {
		rep, ok := ofRule("no-disabled", false)(d)
		if m := budgetValue.FindStringSubmatch(d.Message); m != nil {
			rep.Arg = m[1]
		}
		return rep, ok && d.ID == "singleRun"
	})
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateBudgets(t *goracle.Tape) replayFile {
	h := replayFile{Plain: t.Bool(), Sites: make([]replaySite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = replaySite{Holder: t.Intn(len(replayHolders)), Runs: t.Intn(len(replayRuns)), Generate: t.Bool()}
	}
	return h
}

func budgetStates(h replayFile, _, want goracle.Trace[reports]) []string {
	var s []string
	if len(want[0].Value) > 0 {
		s = append(s, "budget")
	}
	for _, site := range h.Sites {
		if !site.property() && site.Generate && replayRuns[site.Runs].value <= 1 {
			s = append(s, "finite record")
		}
	}
	if h.Plain && len(want[0].Value) == 0 {
		s = append(s, "plain file")
	}
	return s
}

var replayObservation = goracle.Property[replayFile, reports]{
	ID: "lint.replay-observation",
	Law: goracle.Law{Name: "replay observation reports",
		Statement: "singleRun is reported exactly for a goracle.Property literal (through an alias or behind &) that sets Generate and fixes Runs at 0 or 1, in an oracle file. A Runs field of any other literal, such as a witness record, goracle.Parameters, an anonymous struct, or a map, is output data and is not reported.",
		Authority: "docs/lint.md, no-disabled (singleRun reports a property with Generate whose Runs is 0 or 1); upstream tests/replay-observation-oracle.test.js at ef99779, the decision of 2026-10-28 that a finite replay observation is output data.",
		Limits:    "Up to six literals in one file. Type-elided Property literals in a slice are not generated."},
	Owns:     []string{"rule_disabled.go#checkNoDisabled"},
	Generate: generateBudgets,
	Runs:     100,
	Seeds:    []uint64{2026121311},
	States:   []string{"budget", "finite record", "plain file"},
	Constructed: []goracle.Construction[replayFile]{
		{Name: "budget", Enters: []string{"budget"}, Build: func(h replayFile) replayFile {
			h.Sites = append(h.Sites, replaySite{Holder: h.Sites[0].Holder % 3, Runs: 2, Generate: true})
			return h
		}},
		{Name: "record", Enters: []string{"finite record"}, Build: func(h replayFile) replayFile {
			h.Sites = append(h.Sites, replaySite{Holder: 3 + h.Sites[0].Holder%4, Runs: 1, Generate: true})
			return h
		}},
		{Name: "plain", Enters: []string{"plain file", "finite record"}, Build: func(h replayFile) replayFile {
			h.Plain = true
			h.Sites = []replaySite{{Holder: 3 + h.Sites[0].Holder%4, Runs: 1, Generate: true}}
			return h
		}},
	},
	Reached: budgetStates,
	Model:   expectBudgets,
	Driver:  driveBudgets,
	Calibrations: []goracle.Calibration[replayFile, reports]{
		{Name: "rejects wrong report observation: a missing report", Case: "budget", Law: "replay observation reports", Corrupt: dropFirst},
		{Name: "rejects wrong report observation: a spurious report", Case: "plain", Law: "replay observation reports", Corrupt: func(goracle.Trace[reports]) goracle.Trace[reports] {
			return observed(reports{{File: "witness_test.go", Line: replayFirstSite, ID: "singleRun", Arg: "1"}})
		}},
	},
}

// The replay variables: each site reads or writes one name.
type envFile struct {
	Prefix int
	Sites  []envSite
}

type envSite struct{ Call, Name int }

var envPrefixes = []string{"ORACLE", "QUOTA"}

var envCalls = []struct {
	text  string
	write bool
}{
	{`os.Getenv(%s)`, false}, {`os.LookupEnv(%s)`, false}, {`syscall.Getenv(%s)`, false},
	{`os.Setenv(%s, "1")`, true}, {`os.Unsetenv(%s)`, true}, {`t.Setenv(%s, "1")`, true},
}

var envNames = []string{"ORACLE_SEED", "ORACLE_PATH", "ORACLE_PROPERTY", "ORACLE_UNIT", "ORACLE_REPLAY",
	"ORACLE_RUNS", "ORACLE_RUNS_MULTIPLIER", "QUOTA_SEED", "QUOTA_UNIT", "QUOTA_RUNS_MULTIPLIER", "MY_SEED", "HOME"}

const envHeader = `package fixture_test

import (
	"os"
	"syscall"
	"testing"
)

func sites(t *testing.T) {
`

var envFirstSite = strings.Count(envHeader, "\n") + 1

func (h envFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(envHeader)
	for _, s := range h.Sites {
		b.WriteString("\t" + strings.Replace(envCalls[s.Call].text, "%s", `"`+envNames[s.Name]+`"`, 1) + "\n")
	}
	b.WriteString("}\n")
	return map[string]string{"env_oracle_test.go": b.String()}
}

var privateSuffix = regexp.MustCompile(`_(SEED|PATH|PROPERTY|UNIT|REPLAY|RUNS)$`)

// expectEnv: the shared names under prefix P are P_SEED, P_PATH,
// P_PROPERTY, P_UNIT, and ORACLE_REPLAY; code may read them, and may set
// neither them nor P_RUNS_MULTIPLIER (docs/lint.md).
func expectEnv(h envFile) goracle.Trace[reports] {
	p := envPrefixes[h.Prefix] + "_"
	shared := []string{p + "SEED", p + "PATH", p + "PROPERTY", p + "UNIT", "ORACLE_REPLAY"}
	rs := reports{}
	for i, s := range h.Sites {
		name, at := envNames[s.Name], report{File: "env_oracle_test.go", Line: envFirstSite + i}
		switch {
		case envCalls[s.Call].write && (slices.Contains(shared, name) || name == p+"RUNS_MULTIPLIER"):
			at.ID, at.Arg = "sharedWrite", name
		case !envCalls[s.Call].write && privateSuffix.MatchString(name) && !slices.Contains(shared, name):
			at.ID, at.Arg = "replayVariable", name
		default:
			continue
		}
		rs = append(rs, at)
	}
	return observed(rs)
}

var setsName = regexp.MustCompile("` sets ([A-Z_]+) from code")

func driveEnv(h envFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{EnvPrefix: envPrefixes[h.Prefix]}, func(d oraclelint.Diagnostic) (report, bool) {
		rep := report{File: d.File, Line: d.Line, ID: d.ID, Arg: firstQuoted(d)}
		if m := setsName.FindStringSubmatch(d.Message); m != nil {
			rep.Arg = m[1]
		}
		return rep, d.ID == "replayVariable" || d.ID == "sharedWrite"
	})
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateEnv(t *goracle.Tape) envFile {
	h := envFile{Prefix: t.Intn(2), Sites: make([]envSite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = envSite{Call: t.Intn(len(envCalls)), Name: t.Intn(len(envNames))}
	}
	return h
}

func envStates(h envFile, _, want goracle.Trace[reports]) []string {
	var s []string
	for _, r := range want[0].Value {
		s = append(s, r.ID)
	}
	if h.Prefix == 1 {
		s = append(s, "renamed prefix")
	}
	return s
}

func envWith(prefix int, site envSite) func(envFile) envFile {
	return func(h envFile) envFile {
		h.Prefix = prefix
		h.Sites = append(h.Sites, site)
		return h
	}
}

var replayVariables = goracle.Property[envFile, reports]{
	ID: "lint.replay-variables",
	Law: goracle.Law{Name: "replay variables",
		Statement: "A read of a name ending in _SEED, _PATH, _PROPERTY, _UNIT, _REPLAY, or _RUNS that is not a shared variable under the configured prefix is reported as replayVariable; a write of a shared variable or PREFIX_RUNS_MULTIPLIER is reported as sharedWrite; nothing else is.",
		Authority: "docs/lint.md, no-disabled (replayVariable) and replayable-seed (sharedWrite); goracle.Configure's EnvPrefix.",
		Limits:    "Names are string literals; two prefixes."},
	Owns:     []string{"rule_disabled.go#checkNoDisabled", "rule_model.go#checkReplayableSeed"},
	Generate: generateEnv,
	Runs:     100,
	Seeds:    []uint64{2026121312},
	States:   []string{"replayVariable", "sharedWrite", "renamed prefix"},
	Constructed: []goracle.Construction[envFile]{
		{Name: "private read", Enters: []string{"replayVariable"}, Build: envWith(0, envSite{Call: 0, Name: 10})},
		{Name: "shared write", Enters: []string{"sharedWrite"}, Build: envWith(0, envSite{Call: 5, Name: 0})},
		{Name: "renamed", Enters: []string{"renamed prefix", "replayVariable", "sharedWrite"}, Build: func(h envFile) envFile {
			h = envWith(1, envSite{Call: 1, Name: 0})(h)
			return envWith(1, envSite{Call: 3, Name: 9})(h)
		}},
	},
	Reached: envStates,
	Model:   expectEnv,
	Driver:  driveEnv,
	Calibrations: []goracle.Calibration[envFile, reports]{
		{Name: "a shared read reported", Case: "renamed", Law: "replay variables", Corrupt: dropFirst},
		{Name: "a write a line late", Case: "shared write", Law: "replay variables", Corrupt: shiftLine},
	},
}

func TestReplayObservation(t *testing.T) { replayObservation.Run(t) }
func TestReplayVariables(t *testing.T)   { replayVariables.Run(t) }
