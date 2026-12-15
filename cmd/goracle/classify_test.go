package main

import (
	"maps"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

type owned bool

func (g owned) Owns(_ []string, _, _ string) bool { return bool(g) }

func checkRecord(name string, route route.Route) evidence.Record {
	return evidence.Record{Key: evidence.Key{Test: name}, Route: route, Digest: "a", Hits: map[string]bool{"m": true}, Work: 100}
}
func TestJudgingEligibility(t *testing.T) {
	a := checkRecord("A", route.Case)
	b := checkRecord("B", route.FixedSeed)
	c := checkRecord("C", route.RandomSeed)
	b.Kind = "driver"
	d := c
	d.Digest = "b"
	base := compareRuns(execution{Records: records{"A": a, "B": b, "C": c}}, execution{Records: records{"A": a, "B": b, "C": d}})
	m := mutation{ID: "m"}
	row, targets := base.targets(owned(true), m)
	if len(targets) != 1 || targets[0] != "A" || row.Outcome != "" {
		t.Fatalf("eligible %v, row %+v", targets, row)
	}
	a.Kind, a.Law = "violation", "earlier"
	v := base.classify(row, targets, execution{Records: records{"A": a}, Status: "timeout"})
	if v.Outcome != "killed" || v.Law != "earlier" {
		t.Fatalf("earlier violation lost: %+v", v)
	}
	delete(base.rows, "A")
	if row, _ := base.targets(owned(true), m); row.Outcome != "blocked" {
		t.Fatal(row)
	}
	delete(base.rows, "B")
	if row, _ := base.targets(owned(true), m); row.category() != "indeterminate" {
		t.Fatal(row)
	}
	if row, _ := base.targets(owned(false), m); row.Outcome != "unowned" {
		t.Fatal(row)
	}
	if row, _ := base.targets(owned(true), mutation{ID: "other"}); row.Outcome != "unreached" {
		t.Fatal(row)
	}
}
func TestRouteIsEvidence(t *testing.T) {
	for _, tc := range []struct {
		route           route.Route
		kind, law, want string
	}{
		{route.Case, "violation", "balance", "killed"},
		{route.FixedSeed, "violation", "balance", "killed"},
		{route.FixedHistory, "violation", "bounded work", "killed"},
		{route.RandomSeed, "violation", "balance", "random-only-kill"},
		{route.Case, "violation", "reach agreement", "agreement-only-kill"},
		{route.Case, "violation", "", "killed"},
		{route.Calibration, "violation", "balance", "framework-error"},
		{"", "violation", "balance", "unregistered-kill"},
		{route.FixedSeed, "driver", "", "crashed"},
		{route.FixedSeed, "timeout", "", "timeout"},
	} {
		a := checkRecord("random seed: fake", tc.route)
		b := baseline{rows: records{a.Test: a}}
		a.Kind, a.Law = tc.kind, tc.law
		r := b.classify(result{}, []string{a.Test}, execution{Records: records{a.Test: a}})
		if r.category() != tc.want {
			t.Errorf("%+v: %+v", tc, r)
		}
	}
}

// A custom unit can register routes as it runs, so its record names the
// route its failure was found on, which need not be the route its passing
// baseline ended on. The failure's own route decides, as upstream's
// verdicts each keep theirs (oracle-gaps/classify.mjs lines 135 to 140).
// A failure found on a fixed seed and reproduced on a random one kills
// with the counterexample of the final record. A property's units keep
// their routes, so a record on another route is another unit. Only a unit
// on a production route counts work.
func TestCustomRoutes(t *testing.T) {
	base := checkRecord("T", route.RandomSeed)
	property := baseline{rows: records{"T": base}}
	base.Comparison = "custom"
	custom := baseline{rows: records{"T": base}}
	a := base
	a.Route, a.Kind, a.Law, a.Detail = route.FixedSeed, "violation", "balance", "Original trace: 1"
	if row := custom.classify(result{}, []string{"T"}, execution{Records: records{"T": a}}); row.Outcome != "killed" {
		t.Errorf("a failure on a fixed seed: %+v", row)
	}
	if row := property.classify(result{}, []string{"T"}, execution{Records: records{"T": a}}); row.Outcome != "unregistered-kill" {
		t.Errorf("a property's failure on another route: %+v", row)
	}
	verdict := evidence.Record{Key: a.Key, Phase: evidence.Verdict, Route: route.FixedSeed, Kind: "violation", Law: "balance"}
	a.Route = route.RandomSeed
	row := custom.classify(result{}, []string{"T"}, execution{Records: records{"T": a}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
	if row.Outcome != "killed" || !row.RandomAlso || row.Detail != a.Detail {
		t.Errorf("a fixed seed failure reproduced on a random seed: %+v", row)
	}
	none := checkRecord("T", "")
	if base := compareRuns(execution{Records: records{"T": none}}, execution{Records: records{"T": none}}); len(base.work) != 0 {
		t.Errorf("a unit on no route counts work: %+v", base.work)
	}
}

// A unit that broke a law on a fixed seed and then passed its work limit
// or its Timeout is killed by that law, as upstream's early rows make it
// (check.mjs lines 170 to 190). The cut alone, which a clock may explain,
// decides nothing. A law of the property's own named bounded work is a
// broken law, which kills though the unit is clocked, and so is a law with
// no name.
func TestVerdictBeforeCutKills(t *testing.T) {
	a := checkRecord("T", route.FixedSeed)
	b := baseline{rows: records{"T": a}}
	for _, law := range []string{"balance", "bounded work", ""} {
		for _, end := range []string{"violation", "timeout"} {
			verdict := evidence.Record{Key: a.Key, Phase: evidence.Verdict, Route: route.FixedSeed, Kind: "violation", Law: law, Checkpoint: "total"}
			final := a
			final.Kind, final.Clocked = end, true
			if end == "violation" {
				final.Law = "bounded work"
			}
			row := b.classify(result{}, []string{"T"}, execution{Records: records{"T": final}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
			if row.Outcome != "killed" || row.Law != law || len(row.By) != 1 {
				t.Errorf("%q then %s: %+v", law, end, row)
			}
		}
	}
}

// A unit of another file or label can take a baseline unit's test name.
// It is another unit, so the baseline runs disagree, and its failures in a
// mutant's run kill nothing.
func TestTestNameIsNoUnit(t *testing.T) {
	a := checkRecord("T", route.Case)
	b := a
	b.File = "other_test.go"
	if base := compareRuns(execution{Records: records{"T": a}}, execution{Records: records{"T": b}}); base.excluded["T"] != "nondeterministic" {
		t.Errorf("the baseline runs agree: %+v", base)
	}
	b.Kind, b.Law = "violation", "balance"
	verdict := b
	verdict.Phase = evidence.Verdict
	row := baseline{rows: records{"T": a}}.classify(result{}, []string{"T"}, execution{Records: records{"T": b}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
	if row.Outcome != "setup-error" {
		t.Errorf("another unit's failure decided %+v", row)
	}
}

func TestSurvivorEvidence(t *testing.T) {
	a := checkRecord("T", route.FixedSeed)
	for _, tc := range []struct {
		want string
		edit func(*evidence.Record, *evidence.Record, *mutation)
	}{
		{"not-infected", func(_, _ *evidence.Record, m *mutation) { m.Operator, m.Original = "binary-swap", ">" }},
		{"not-observed", func(x, _ *evidence.Record, m *mutation) {
			m.Operator, m.Original = "binary-swap", ">"
			x.Infected = map[string]bool{m.ID: true}
		}},
		// Upstream classes a reached arithmetic swap not-observed, infected
		// or not (classify.mjs:590-604).
		{"not-observed", func(_, _ *evidence.Record, _ *mutation) {}},
		{"branch-never-taken", func(_, _ *evidence.Record, m *mutation) { m.Operator = "if-false" }},
		{"not-observed", func(x, _ *evidence.Record, m *mutation) {
			m.Operator = "if-false"
			x.Infected = map[string]bool{m.ID: true}
		}},
		{"not-judged", func(_, y *evidence.Record, _ *mutation) { y.Digest = "b" }},
		{"not-distinguished", func(_, y *evidence.Record, m *mutation) { m.Operator = "delete-call"; y.Work = 200; y.Clocked = true }},
		// An unmeasured operator is not-distinguished before its infection
		// counts (classify.mjs:586).
		{"not-distinguished", func(x, _ *evidence.Record, m *mutation) {
			m.Operator = "value-zero"
			x.Infected = map[string]bool{m.ID: true}
		}},
		{"not-distinguished", func(_, _ *evidence.Record, m *mutation) { m.Operator, m.Original = "binary-swap", "&&" }},
		{"extra-work", func(x, y *evidence.Record, _ *mutation) { x.Ratio = 110; y.Work = 110 }},
		{"killed", func(x, y *evidence.Record, _ *mutation) { x.Ratio = 110; y.Work = 111 }},
		{"indeterminate", func(_, y *evidence.Record, _ *mutation) { y.Kind, y.Law, y.Clocked = "violation", "bounded work", true }},
		// A deadlock is a state, which no clock explains.
		{"killed", func(_, y *evidence.Record, _ *mutation) { y.Kind, y.Law, y.Clocked = "violation", "no progress", true }},
		{"dead-code", func(_, _ *evidence.Record, m *mutation) { m.Evidence = "dead code" }},
		{"outside-annotation", func(_, _ *evidence.Record, m *mutation) { m.Outside = "negative number" }},
	} {
		x, y, m := a, a, mutation{ID: "m", Operator: "arithmetic-swap", Original: "+"}
		tc.edit(&x, &y, &m)
		base := baseline{rows: records{"T": x}, work: map[string]uint64{"T": 100}}
		run := execution{Records: maps.Clone(base.rows)}
		run.Records["T"] = y
		row := base.classify(result{mutation: m}, []string{"T"}, run)
		if row.category() != tc.want {
			t.Errorf("%s: %+v", tc.want, row)
		}
		if tc.want == "extra-work" && row.Work.Bound != "1.09" {
			t.Errorf("ratio suggestion %+v", row.Work)
		}
	}
}
