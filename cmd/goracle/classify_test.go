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

// A unit that broke a law on a fixed seed and then passed its work limit
// is killed by that law, as upstream's early rows make it (check.mjs lines
// 170 to 190). The cut alone, which a clock may explain, decides nothing.
func TestVerdictBeforeCutKills(t *testing.T) {
	a := checkRecord("T", route.FixedSeed)
	b := baseline{rows: records{"T": a}}
	verdict := evidence.Record{Key: a.Key, Phase: evidence.Verdict, Route: route.FixedSeed, Kind: "violation", Law: "balance", Checkpoint: "total"}
	a.Kind, a.Law, a.Clocked = "violation", "bounded work", true
	row := b.classify(result{}, []string{"T"}, execution{Records: records{"T": a}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
	if row.Outcome != "killed" || row.Law != "balance" || len(row.By) != 1 {
		t.Fatalf("%+v", row)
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
