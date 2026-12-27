package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// owned owns and lists every site, or none.
type owned bool

func (g owned) Owns(_ []string, _, _ string) bool  { return bool(g) }
func (g owned) Lists(_ []string, _, _ string) bool { return bool(g) }

// reachedOnly owns every site through a call tree and lists none.
type reachedOnly struct{}

func (reachedOnly) Owns(_ []string, _, _ string) bool  { return true }
func (reachedOnly) Lists(_ []string, _, _ string) bool { return false }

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
	row, reached := base.targets(owned(true), m)
	if !slices.Equal(reached, []string{"A", "B", "C"}) || row.Outcome != "" {
		t.Fatalf("reached %v, row %+v", reached, row)
	}
	a.Kind, a.Law = "violation", "earlier"
	v := base.classify(row, reached, execution{Records: records{"A": a}, Status: "timeout"})
	if v.Outcome != "killed" || v.Law != "earlier" {
		t.Fatalf("earlier violation lost: %+v", v)
	}
	delete(base.rows, "A")
	if row, _ := base.targets(owned(true), m); row.settle().Outcome != "blocked" {
		t.Fatal(row)
	}
	delete(base.rows, "B")
	if row, _ := base.targets(owned(true), m); row.category() != "indeterminate" {
		t.Fatal(row)
	}
	if row, _ := base.targets(owned(false), m); row.settle().Outcome != "uncovered" || row.Detected != "" {
		t.Fatal(row)
	}
	if row, _ := base.targets(owned(true), mutation{ID: "other"}); row.Outcome != "unreached" {
		t.Fatal(row)
	}
}

// A mutant that no owner reached waits for the failing owners of a test file
// where every test failed, since that file judged nothing. With a passing
// test in the file it is unreached.
func TestFileWithNoPassingTest(t *testing.T) {
	a, f := checkRecord("A", route.Case), checkRecord("F", route.Case)
	a.File, f.File, a.Hits, f.Hits = "a_test.go", "f_test.go", nil, nil
	b := baseline{rows: records{"A": a, "F": f}, excluded: map[string]exclusion{"F": "failing violation"}}
	if row, _ := b.targets(owned(true), mutation{ID: "m"}); row.settle().Outcome != "blocked" || !slices.Equal(row.BlockedBy, []string{"F"}) {
		t.Errorf("no test of the file passed: %+v", row)
	}
	a.File = f.File
	b.rows["A"] = a
	if row, _ := b.targets(owned(true), mutation{ID: "m"}); row.Outcome != "unreached" {
		t.Errorf("another test of the file passed: %+v", row)
	}
}

// Every owner that judges, whether or not it reached the mutant, judges its
// run by its failures, as every test of upstream's owner files does: a test
// can read what a reaching one saved. An owner left out judges nothing. A
// mutant that only a failing owner reached still runs when another owner
// judges, and is blocked unless a kill decides.
func TestEveryStableOwnerJudges(t *testing.T) {
	reaching, later, flaky, failing := checkRecord("A", route.Case), checkRecord("R", route.Case), checkRecord("N", route.Case), checkRecord("F", route.Case)
	later.Hits, flaky.Hits = nil, nil
	broke := func(r evidence.Record) evidence.Record { r.Kind, r.Law = "violation", "strict"; return r }
	for _, tc := range []struct {
		name string
		run  records
		want outcome
		by   string
	}{
		{"a later owner fails", records{"A": reaching, "R": broke(later), "N": flaky, "F": failing}, "killed", "R"},
		{"a nondeterministic owner fails", records{"A": reaching, "R": later, "N": broke(flaky), "F": failing}, "not-observed", ""},
		{"a later owner fails what only a failing owner reached", records{"R": broke(later), "N": flaky, "F": failing}, "killed", "R"},
		{"nothing fails what only a failing owner reached", records{"R": later, "N": flaky, "F": failing}, "blocked", ""},
	} {
		b := baseline{rows: records{"R": later, "N": flaky, "F": failing}, excluded: map[string]exclusion{"N": "nondeterministic", "F": "failing violation"}}
		if _, ok := tc.run["A"]; ok {
			b.rows["A"] = reaching
		}
		row, reached := b.targets(owned(true), mutation{ID: "m"})
		if row = b.classify(row, reached, execution{Records: tc.run}).settle(); row.category() != tc.want || row.Test != tc.by {
			t.Errorf("%s: %+v", tc.name, row)
		}
	}
}

// A run of fewer tests stands for the whole schedule only when each unit it
// keeps records what the first pass recorded for it.
func TestShortenedRun(t *testing.T) {
	want := checkRecord("T/u", route.Case)
	b := baseline{first: execution{Records: records{"T/u": want, "U/u": checkRecord("U/u", route.Case)}}}
	for _, tc := range []struct {
		name string
		edit func(*evidence.Record)
		same bool
	}{
		{"the same", func(*evidence.Record) {}, true},
		{"other observations", func(r *evidence.Record) { r.Digest = "b" }, false},
		{"another result", func(r *evidence.Record) { r.Kind = "violation" }, false},
		{"other work", func(r *evidence.Record) { r.Work++ }, false},
		{"another reach", func(r *evidence.Record) { r.Hits = map[string]bool{"n": true} }, false},
		{"another infection", func(r *evidence.Record) { r.Infected = map[string]bool{"m": true} }, false},
	} {
		got := want
		tc.edit(&got)
		if b.reproduces([]string{"T"}, execution{Records: records{"T/u": got}}) != tc.same {
			t.Errorf("%s: reproduces is %t", tc.name, !tc.same)
		}
	}
}

func TestRouteIsEvidence(t *testing.T) {
	for _, tc := range []struct {
		route     route.Route
		kind, law string
		want      outcome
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
		r := b.classify(result{Owners: []string{a.Test}}, []string{a.Test}, execution{Records: records{a.Test: a}})
		if r.category() != tc.want {
			t.Errorf("%+v: %+v", tc, r)
		}
	}
}

// A custom unit can register routes as it runs, so its record names the
// route its failure was found on, which need not be the route its passing
// baseline ended on. The failure's own route decides, as upstream's
// verdicts each keep theirs.
// A failure found on a fixed seed and reproduced on a random one kills
// with the counterexample of the final record. A property's units keep
// their routes, so a record on another route is another unit. Only a rise
// in work on a production route judges.
func TestCustomRoutes(t *testing.T) {
	base := checkRecord("T", route.RandomSeed)
	property := baseline{rows: records{"T": base}}
	base.Comparison = "custom"
	custom := baseline{rows: records{"T": base}}
	a := base
	a.Route, a.Kind, a.Law, a.Detail = route.FixedSeed, "violation", "balance", "Original trace: 1"
	if row := custom.classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": a}}); row.Outcome != "killed" {
		t.Errorf("a failure on a fixed seed: %+v", row)
	}
	if row := property.classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": a}}); row.Outcome != "unregistered-kill" {
		t.Errorf("a property's failure on another route: %+v", row)
	}
	verdict := evidence.Record{Key: a.Key, Phase: evidence.Verdict, Route: route.FixedSeed, Kind: "violation", Law: "balance"}
	a.Route = route.RandomSeed
	row := custom.classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": a}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
	if row.Outcome != "killed" || !row.RandomAlso || row.Detail != a.Detail {
		t.Errorf("a fixed seed failure reproduced on a random seed: %+v", row)
	}
	none := checkRecord("T", "")
	none.Ratio = 1
	more := none
	more.Work = 200
	if row := compareRuns(execution{Records: records{"T": none}}, execution{Records: records{"T": none}}).classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": more}}); row.Outcome != "survived" || row.Work != nil {
		t.Errorf("a unit on no route judged its work: %+v", row)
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
				final.Law, final.Cut = "bounded work", true
			}
			row := b.classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": final}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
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
	row := baseline{rows: records{"T": a}}.classify(result{Owners: []string{"T"}}, []string{"T"}, execution{Records: records{"T": b}, Verdicts: map[string][]evidence.Record{"T": {verdict}}})
	if row.Outcome != "setup-error" {
		t.Errorf("another unit's failure decided %+v", row)
	}
}

func TestSurvivorEvidence(t *testing.T) {
	a := checkRecord("T", route.FixedSeed)
	for _, tc := range []struct {
		want outcome
		edit func(*evidence.Record, *evidence.Record, *mutation)
	}{
		{"not-infected", func(_, _ *evidence.Record, m *mutation) { m.Operator, m.Original = "binary-swap", ">" }},
		{"not-observed", func(x, _ *evidence.Record, m *mutation) {
			m.Operator, m.Original = "binary-swap", ">"
			x.Infected = map[string]bool{m.ID: true}
		}},
		// Upstream classes a reached arithmetic swap not-observed, infected
		// or not.
		{"not-observed", func(_, _ *evidence.Record, _ *mutation) {}},
		{"branch-never-taken", func(_, _ *evidence.Record, m *mutation) { m.Operator = "if-false" }},
		{"not-observed", func(x, _ *evidence.Record, m *mutation) {
			m.Operator = "if-false"
			x.Infected = map[string]bool{m.ID: true}
		}},
		{"not-judged", func(_, y *evidence.Record, _ *mutation) { y.Digest = "b" }},
		{"not-distinguished", func(_, y *evidence.Record, m *mutation) { m.Operator = "delete-call"; y.Work = 200; y.Clocked = true }},
		// An unmeasured operator is not-distinguished before its infection
		// counts.
		{"not-distinguished", func(x, _ *evidence.Record, m *mutation) {
			m.Operator = "value-zero"
			x.Infected = map[string]bool{m.ID: true}
		}},
		{"not-distinguished", func(_, _ *evidence.Record, m *mutation) { m.Operator, m.Original = "binary-swap", "&&" }},
		{"extra-work", func(x, y *evidence.Record, _ *mutation) { x.Ratio = 110; y.Work = 110 }},
		{"killed", func(x, y *evidence.Record, _ *mutation) { x.Ratio = 110; y.Work = 111 }},
		{"indeterminate", func(_, y *evidence.Record, _ *mutation) {
			y.Kind, y.Law, y.Cut, y.Clocked = "violation", "bounded work", true, true
		}},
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
		row := base.classify(result{mutation: m, Owners: []string{"T"}}, []string{"T"}, run)
		if row.category() != tc.want {
			t.Errorf("%s: %+v", tc.want, row)
		}
		if tc.want == "extra-work" && row.Work.Bound != "1.09" {
			t.Errorf("ratio suggestion %+v", row.Work)
		}
	}
}

// A cut decides only by a count that no clock could move, and only in a
// unit that judges. Any other cut is a gap, and the mutant is
// indeterminate unless a kill decides, as upstream's spin is.
func TestCutNeedsAStableCount(t *testing.T) {
	a := checkRecord("A", route.FixedSeed)
	n := checkRecord("N", route.FixedSeed)
	cut := func(r evidence.Record, clocked bool) evidence.Record {
		r.Kind, r.Law, r.Cut, r.Clocked, r.Work = "violation", "bounded work", true, clocked, 1_000_001
		return r
	}
	for _, tc := range []struct {
		name     string
		run      records
		counted  bool
		want     outcome
		decision string
	}{
		{"counted and unclocked", records{"A": cut(a, false), "N": n}, true, "killed", "A"},
		{"clocked", records{"A": cut(a, true), "N": n}, true, "indeterminate", "A"},
		{"no stable count", records{"A": cut(a, false), "N": n}, false, "indeterminate", "A"},
		{"a nondeterministic owner", records{"A": a, "N": cut(n, false)}, true, "indeterminate", "N"},
	} {
		b := baseline{rows: records{"A": a, "N": n}, excluded: map[string]exclusion{"N": "nondeterministic"}, work: map[string]uint64{}, most: map[string]uint64{"": 100}}
		if tc.counted {
			b.work["A"] = 100
		}
		row, eligible := b.targets(owned(true), mutation{ID: "m"})
		row = b.classify(row, eligible, execution{Records: tc.run})
		if row.category() != tc.want || row.Test != tc.decision {
			t.Errorf("%s: %+v", tc.name, row)
		}
	}
}

// A mutant's counted units share one budget, 10 times the most work of a
// unit of each owner's file. The unit whose work passes it fails bounded
// work, and its own verdicts and every later record are ignored. A clocked
// unit's work is not charged (check.mjs lines 2866 and 3416 to 3436).
func TestWorkBudget(t *testing.T) {
	b := baseline{rows: records{}, work: map[string]uint64{}, most: map[string]uint64{"a_test.go": 40_000}}
	run := execution{Records: records{}, Verdicts: map[string][]evidence.Record{}}
	var eligible []string
	for i, name := range []string{"C", "U1", "U2", "U3", "U4"} {
		r := checkRecord(name, route.FixedSeed)
		r.File, r.Seq, r.Work = "a_test.go", uint64(i+1), 40_000
		b.rows[name], b.work[name] = r, r.Work
		eligible = append(eligible, name)
		r.Work = 150_000
		if name == "C" {
			r.Work, r.Clocked = 1_000_000, true
		}
		run.Records[name] = r
	}
	u3, u4 := run.Records["U3"], run.Records["U4"]
	run.Verdicts["U3"] = []evidence.Record{{Key: u3.Key, Phase: evidence.Verdict, Seq: 4, Route: route.FixedSeed, Kind: "violation", Law: "balance"}}
	u4.Kind, u4.Law = "violation", "balance"
	run.Records["U4"] = u4
	row := b.classify(result{Owners: eligible}, eligible, run)
	if row.Outcome != "killed" || row.Test != "U3" || !slices.Equal(row.Laws, []string{"bounded work"}) || !slices.Equal(row.By, []string{"U3"}) {
		t.Errorf("the third counted unit passed the budget of 400000: %+v", row)
	}
}

// A result says how its run ended: by the counterexample alone, the cause of
// a cut that decides nothing, or the log of a process that crashed with every
// unit passed. A run past its budget did not time out.
func TestHowARunEnded(t *testing.T) {
	a := checkRecord("A", route.RandomSeed)
	a.Operands = map[string][]string{"m": {"1", "2", "3", "4"}}
	broke, stuck, over := a, a, a
	broke.Kind, broke.Law, broke.Detail = "violation", "balance", "1 is not 2\nreplay: goracle replay"
	stuck.Kind, stuck.Law = "violation", "no progress"
	over.Work = workFloor + 1
	for _, tc := range []struct {
		name     string
		category outcome
		detail   string
		excluded map[string]exclusion
		run      execution
	}{
		{"a broken law", "random-only-kill", "1 is not 2", nil, execution{Records: records{"A": broke}}},
		{"a flaky test's deadlock", "indeterminate", "no progress", map[string]exclusion{"A": "nondeterministic"}, execution{Records: records{"A": stuck}}},
		{"a crash after every unit", "crashed", "exit 2", nil, execution{Records: records{"A": a}, Status: "crashed", Log: "exit 2"}},
		{"a failure outside every unit", "crashed", "a late call", nil, execution{Records: records{"TestA/a/A": a}, Failed: []string{"TestA/a", "TestA"}, Printed: map[string]string{"TestA/a": "a late call"}}},
		{"a timeout past the budget", "random-only-kill", "the mutant's units did 100001 operations, past its budget of 100000", nil, execution{Records: records{"A": over}, Status: "timeout"}},
	} {
		b := baseline{rows: records{"A": a}, excluded: tc.excluded, work: map[string]uint64{"A": 100}}
		row := b.classify(result{mutation: mutation{ID: "m"}, Owners: []string{"A"}}, []string{"A"}, tc.run)
		if row.category() != tc.category || row.Detail != tc.detail || len(row.Operands) > 3 {
			t.Errorf("%s: %+v", tc.name, row)
		}
	}
}

// The law a unit ended with comes after the others it broke, though the unit
// wrote its verdict first.
func TestFinalLawComesLast(t *testing.T) {
	final := checkRecord("A", route.Case)
	final.Kind, final.Law = "violation", "balance"
	limit := final
	limit.Law = "limit"
	b := baseline{rows: records{"A": checkRecord("A", route.Case)}}
	row := b.classify(result{Owners: []string{"A"}}, []string{"A"}, execution{Records: records{"A": final}, Verdicts: map[string][]evidence.Record{"A": {final, limit}}})
	if row.Law != "limit" || !slices.Equal(row.Laws, []string{"limit", "balance"}) {
		t.Errorf("laws out of order: %+v", row)
	}
}

// Each outcome outranks every outcome after it, whichever unit shows it.
func TestPrecedence(t *testing.T) {
	order := []outcome{"killed", "timeout", "agreement-only-kill", "random-only-kill", "unregistered-kill", "crashed", "framework-error", "setup-error", "survived"}
	show := func(want outcome, name string) (evidence.Record, *evidence.Record) {
		r := checkRecord(name, route.Case)
		a := r
		switch want {
		case "killed":
			a.Kind, a.Law = "violation", "balance"
		case "timeout":
			a.Kind = "timeout"
		case "agreement-only-kill":
			a.Kind, a.Law = "violation", "reach agreement"
		case "random-only-kill":
			r.Route, a.Route, a.Kind, a.Law = route.RandomSeed, route.RandomSeed, "violation", "balance"
		case "unregistered-kill":
			a.Route, a.Kind, a.Law = route.FixedSeed, "violation", "balance"
		case "crashed":
			a.Kind = "driver"
		case "framework-error":
			r.Route, a.Route, a.Kind, a.Law = route.Calibration, route.Calibration, "violation", "balance"
		case "setup-error":
			return r, nil
		}
		return r, &a
	}
	for i, high := range order {
		for _, low := range order[i+1:] {
			for _, names := range [][2]string{{"A", "B"}, {"B", "A"}} {
				b := baseline{rows: records{}}
				run := execution{Records: records{}}
				for j, want := range []outcome{high, low} {
					r, a := show(want, names[j])
					b.rows[r.Test] = r
					if a != nil {
						run.Records[r.Test] = *a
					}
				}
				if row := b.classify(result{Owners: []string{"A", "B"}}, []string{"A", "B"}, run); row.Outcome != high {
					t.Errorf("%s in %s and %s in %s: %+v", high, names[0], low, names[1], row)
				}
			}
		}
	}
}

// A mutant that no owner lists is uncovered, whatever its reaching owners
// judged but a kill, and keeps what they judged. --ordinary runs for an
// uncovered survivor or unreached mutant, never for an uncovered crash.
func TestUnlistedObligation(t *testing.T) {
	a := checkRecord("A", route.Case)
	b := baseline{rows: records{"A": a}, excluded: map[string]exclusion{}}
	broke, crashed := a, a
	broke.Kind, broke.Law, crashed.Kind = "violation", "strict", "driver"
	row, reached := b.targets(reachedOnly{}, mutation{ID: "m"})
	for _, tc := range []struct {
		run               evidence.Record
		outcome, detected outcome
		ordinary          bool
	}{
		{broke, "killed", "", false},
		{a, "uncovered", "not-observed", true},
		{crashed, "uncovered", "crashed", false},
	} {
		if v := b.classify(row, reached, execution{Records: records{"A": tc.run}}).settle(); v.Outcome != tc.outcome || v.Detected != tc.detected || v.ordinary() != tc.ordinary {
			t.Errorf("%s: %+v", tc.outcome, v)
		}
	}
	if v, _ := b.targets(reachedOnly{}, mutation{ID: "other"}); v.settle().Detected != "unreached" || !v.settle().ordinary() {
		t.Errorf("an uncovered unreached mutant: %+v", v.settle())
	}
}
