package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// chunked is a package whose mutants show how their runs are chosen. Store
// saves a value that TestStore never observes and TestSaved, which owns
// Store and never calls it, reads. TestSmall never passes Small a number
// above four.
var chunked = map[string]string{
	"p.go": `package p

var Saved int

func Store(n int) { Saved = n + 1 }

func Positive(n int) bool { return n > 0 }

func Small(n int) bool {
	if n > 5 {
		return false
	}
	return true
}
`,
	"p_test.go": `package p

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func law(statement string) goracle.Law {
	return goracle.Law{Statement: statement, Authority: "chunks fixture", Limits: "Small numbers."}
}

func TestStore(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "store", Law: law("Store returns."), Owns: []string{"p.go#Store"},
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), Runs: 3, FixedSeeds: []uint64{1}, Fixed: []goracle.FixedHistory[int]{{Name: "one", History: 1}}},
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "stored", Value: n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			Store(0)
			observe("stored", n)
			return nil
		},
		Check: goracle.Exact[int],
		Calibrations: []goracle.Calibration[int]{{Name: "wrong", History: goracle.Fixed("one"), Law: "stored", Fault: goracle.Corrupt(func(tr goracle.Trace, _ int) (goracle.Trace, bool) {
			tr[0].Value = -1
			return tr, true
		})}},
	})
}

func TestSaved(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "saved", Law: law("Store saved one more than zero."), Owns: []string{"p.go#Store"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "saved", Value: 1}} },
		Driver: func(_ context.Context, _ int, observe goracle.Observe) error {
			observe("saved", Saved)
			return nil
		},
		Check: goracle.Exact[int],
	})
}

func TestPositive(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "positive", Law: law("Positive says whether n is above zero."), Owns: []string{"p.go#Positive"},
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), Runs: 3, FixedSeeds: []uint64{1}, Fixed: []goracle.FixedHistory[int]{{Name: "zero", History: 0}, {Name: "one", History: 1}}},
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "positive", Value: n > 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("positive", Positive(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}

func TestSmall(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "small", Law: law("Small says whether n is at most five."), Owns: []string{"p.go#Small"},
		Histories: goracle.Enumerated[int]{Cases: []int{0, 4}},
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "small", Value: n <= 5}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("small", Small(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
`,
}

// A mutant runs the units that reached it, in chunks: named histories, then
// generated units, then determinism units, and never a calibration. It
// stops at the first chunk that kills it. A test that only reads what a
// reaching test saved judges nothing, so the swap in Store, which a run of
// every owner kills through TestSaved, survives. A mutant that changed no
// value in the baseline gets no run, and the class a run would give it.
func TestChunks(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "out")
	code, output, r, _ := gapsIn(t, dir, nil, "--package", module(t, chunked))
	b, err := os.ReadFile(filepath.Join(dir, "test-output.log"))
	if code != 0 || err != nil {
		t.Fatalf("exit %d, %v: %s", code, err, output)
	}
	runs := map[string][]string{}
	for line := range strings.Lines(string(b)) {
		if id, filter, ok := strings.Cut(strings.TrimPrefix(line, "=== "), " "); ok && strings.HasPrefix(line, "=== p.go:") {
			runs[id] = append(runs[id], strings.TrimSpace(filter))
		}
	}
	got := map[string]result{}
	for _, row := range r.Results {
		got[row.ID] = row
	}
	if store := got["p.go:5:31"]; store.Operator != "arithmetic-swap" || store.Class != classNotObserved {
		t.Errorf("a kill by a test that does not reach the mutant counts: %+v", store)
	}
	if want := []string{
		"^TestStore$/^store$/^fixed_history:_one$",
		"^TestStore$/^store$/^fixed_seed_1:_generated$|^TestStore$/^store$/^random_seed:_generated$",
		"^TestStore$/^store$/^determinism:_fixed_history:_one$|^TestStore$/^store$/^determinism:_generated_0$|^TestStore$/^store$/^determinism:_generated_1$|^TestStore$/^store$/^determinism:_generated_2$",
	}; !slices.Equal(runs["p.go:5:31"], want) {
		t.Errorf("the chunks of a survivor:\n%s\nwant\n%s", strings.Join(runs["p.go:5:31"], "\n"), strings.Join(want, "\n"))
	}
	if positive := got["p.go:7:38"]; positive.Outcome != outcomeKilled || len(runs["p.go:7:38"]) != 1 {
		t.Errorf("a kill in the first chunk ran %q: %+v", runs["p.go:7:38"], positive)
	}
	for id, class := range map[string]outcome{"p.go:10:5:if-false": classBranchNeverTaken, "p.go:10:7": classNotInfected} {
		if row := got[id]; row.Class != class || runs[id] != nil {
			t.Errorf("%s changed no value, ran %q: %+v", id, runs[id], row)
		}
	}
	if r.Evidence.Unchanged != 2 || r.Evidence.Computed != 6 {
		t.Errorf("evidence %+v", r.Evidence)
	}
}

// primed is a package whose TestReady reads what TestPrime set. A chunk
// leaves TestPrime out, and with no mutant active TestReady then reads the
// file SETUP and fails outside its unit, unless the file says "pass".
var primed = map[string]string{
	"p.go": `package p

var set bool

func Prime() { set = true }

func Ready() bool { return set && true }
`,
	"p_test.go": `package p

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func check(t *testing.T, id string, model, driver func() bool) {
	goracle.Run(t, goracle.Property[bool, goracle.Trace]{
		ID: id, Law: goracle.Law{Statement: "The value is right.", Authority: "chunks fixture", Limits: "One call."}, Owns: []string{"p.go"},
		Histories: goracle.Enumerated[bool]{Cases: []bool{true}},
		Model:     func(bool, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "value", Value: model()}} },
		Driver: func(_ context.Context, _ bool, observe goracle.Observe) error {
			observe("value", driver())
			return nil
		},
		Check: goracle.Exact[bool],
	})
}

func TestPrime(t *testing.T) {
	check(t, "prime", func() bool { return true }, func() bool { Prime(); return set })
}

func TestReady(t *testing.T) {
	check(t, "ready", func() bool { return set }, func() bool {
		ready := Ready()
		if !set && !ready {
			if b, _ := os.ReadFile(SETUP); string(b) != "pass" {
				t.Error("not set up")
			}
		}
		return ready
	})
}
`,
}

// A chunk's kill does not stand when a test fails outside its units in the
// chunk's run with no mutant active. That run decides the result, so a file
// that only it reads, and that no input names, keeps the result out of the
// store.
func TestChunkConfirmation(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	setup := filepath.Join(temp, "setup")
	dir := module(t, map[string]string{"p.go": primed["p.go"], "p_test.go": strings.ReplaceAll(primed["p_test.go"], "SETUP", strconv.Quote(setup))})
	for _, tc := range []struct {
		setup string
		want  outcome
	}{{"pass", outcomeKilled}, {"fail", outcomeSurvived}} {
		if err := os.WriteFile(setup, []byte(tc.setup), 0o600); err != nil {
			t.Fatal(err)
		}
		code, output, r, _ := gapsIn(t, filepath.Join(temp, tc.setup), []string{"GORACLE_GAPS_CACHE=" + filepath.Join(temp, "cache")}, "--no-store=false", "--package", dir, "--only", "p.go:7:32")
		if code != 0 || len(r.Results) != 1 || r.Results[0].Outcome != tc.want || r.Evidence.Reused != 0 {
			t.Errorf("setup %s: exit %d, %+v, %+v\n%s", tc.setup, code, r.Evidence, r.Results, output)
		}
	}
}

// A failure outside the units decides nothing when the same tests fail so
// with no mutant active.
func TestChunkConfirmsAFailureOutsideUnits(t *testing.T) {
	t.Parallel()
	survives(t, map[string]string{"p.go": primed["p.go"], "p_test.go": needsPrime}, "p.go:7:32", "--only", "p.go:7:32")
}

// needsPrime is primed's test file when TestReady always fails without what
// TestPrime set, and never kills.
var needsPrime = strings.NewReplacer("SETUP", `"missing"`, "!set && !ready", "!set", "return ready\n", "return ready && set\n").Replace(primed["p_test.go"])

// survives checks that a gap check of the package finds the mutant with that
// id surviving.
func survives(t *testing.T, files map[string]string, id string, args ...string) {
	t.Helper()
	code, output, r, _ := gapsIn(t, filepath.Join(t.TempDir(), "out"), nil, append([]string{"--package", module(t, files)}, args...)...)
	i := slices.IndexFunc(r.Results, func(row result) bool { return row.ID == id })
	if code != 0 || i < 0 || r.Results[i].Outcome != outcomeSurvived {
		t.Errorf("exit %d, %+v\n%s", code, r.Results, output)
	}
}

// The run that decides instead of a chunk may leave out a test file, and so
// setup whose lack only fails a test outside its units.
func TestReducedScheduleReproducesFailuresOutsideUnits(t *testing.T) {
	t.Parallel()
	header := strings.NewReplacer("\t\"os\"\n", "", "id string, model, driver", "id string, act", "model()", "true", "driver()", "act()").Replace(primed["p_test.go"][:strings.Index(primed["p_test.go"], "func TestPrime")])
	survives(t, map[string]string{
		"p.go": "package p\n\nfunc One() int { return 1 }\n\nfunc Two() int { return 2 }\n",
		"a_test.go": strings.NewReplacer("check(", "checkOne(", `"p.go"`, `"p.go#One"`).Replace(header) + `var set bool

func TestPrime(t *testing.T) {
	checkOne(t, "prime", func() bool { set = true; return One() == 1 })
}
`,
		"b_test.go": strings.ReplaceAll(header, `"p.go"`, `"p.go#Two"`) + `func TestReady(t *testing.T) {
	check(t, "ready", func() bool { return Two() > 0 || true })
	if !set {
		t.Error("not set up")
	}
}
`,
	}, "p.go:5:25")
}

// A test that failed in the baseline's first run only is flaky, so its
// failure with a mutant says nothing.
func TestFlakyFailureOutsideUnits(t *testing.T) {
	t.Parallel()
	survives(t, map[string]string{"p.go": primed["p.go"], "p_test.go": strings.NewReplacer("SETUP", `"missing"`, "!set && !ready", "false", "return ready\n", "return ready && set\n").Replace(primed["p_test.go"]) + `
// TestFlaky fails in the plain run of the baseline, and in each run after the
// two instrumented ones.
func TestFlaky(t *testing.T) {
	check(t, "flaky", func() bool { return true }, func() bool { return Ready() || true })
	runs, _ := os.ReadFile("runs")
	_ = os.WriteFile("runs", append(runs, '.'), 0o600)
	if len(runs) == 0 || len(runs) > 2 {
		t.Error("flaky")
	}
}
`}, "p.go:7:32", "--only", "p.go:7:32")
}

// A mutant whose code calls a probe for a history that has ended fails the
// property's test, outside every unit, so it is no survivor.
func TestLateProbeCallIsNoSurvivor(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{
		"p.go": `package p

import (
	"context"

	"github.com/chrisprijic/goracle/probe"
)

var last context.Context

func Big(ctx context.Context, n int) int {
	probe.Report(ctx, "p#big", n > 0)
	last = ctx
	return n
}
`,
		"p_test.go": `package p

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func Test(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "big", Law: goracle.Law{Statement: "Big returns its input.", Authority: "chunks fixture", Limits: "Two numbers."}, Owns: []string{"p.go"},
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 1), Runs: 1, FixedSeeds: []uint64{1},
			Fixed:    []goracle.FixedHistory[int]{{Name: "zero", History: 0}, {Name: "one", History: 1}},
			Measured: []goracle.State{{Name: "big", Probe: "p#big", Histories: goracle.ProbeHistories{Entered: goracle.Fixed("one"), NotEntered: goracle.Fixed("zero")}}},
		},
		Predict: func(n int) map[string]bool { return map[string]bool{"big": n > 0} },
		Model:   func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "n", Value: n}} },
		Driver: func(ctx context.Context, n int, observe goracle.Observe) error {
			observe("n", Big(ctx, n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
`,
	})
	mutants := t.TempDir()
	late := `[{"id":"late","source":"p.go","find":"\tlast = ctx","replace":"\tif last != nil {\n\t\tprobe.Report(last, \"p#big\", true)\n\t}\n\tlast = ctx","author":"test","intent":"finish the last call's work"}]`
	if err := os.WriteFile(filepath.Join(mutants, "late.json"), []byte(late), 0o600); err != nil {
		t.Fatal(err)
	}
	code, output, r, _ := gapsIn(t, filepath.Join(t.TempDir(), "out"), nil, "--package", dir, "--mutants", mutants, "--only", "authored:late")
	if code != 0 || len(r.Results) != 1 || r.Results[0].Outcome != outcomeCrashed || r.Results[0].Test != "Test/big" || !strings.Contains(r.Results[0].Detail, "was called after its history's driver returned") {
		t.Errorf("exit %d, %+v\n%s", code, r.Results, output)
	}
}

// A later run of the same mutant, in which a unit of the same test fails,
// hides no failure outside the units, and a unit that only the mutant's run
// has fails inside one.
func TestFailedOnlyHere(t *testing.T) {
	const unit, renamed = "Test/p/unit", "Test/p/renamed"
	b := baseline{rows: records{unit: {}}, excluded: map[string]exclusion{unit: nondeterministic}, failed: []string{"Test", "Test/before"}}
	late := execution{Records: records{unit: {}}, Failed: []string{"Test/p", "Test"}, Printed: map[string]string{"Test/p": "a late call"}}
	want := []verdict{{test: "Test/p", detail: "a late call"}}
	if late.Outside = b.failedOnlyHere(late); !slices.Equal(late.Outside, want) {
		t.Errorf("a late call: %+v", late.Outside)
	}
	flaky := execution{Records: records{unit: {Kind: "violation"}}, Failed: []string{unit, "Test/p", "Test"}, Printed: map[string]string{"Test/p": "another line"}}
	for name, run := range map[string]execution{
		"a unit fails":              flaky,
		"a new unit fails":          {Records: records{renamed: {Kind: "violation"}}, Failed: []string{renamed, "Test/p", "Test"}},
		"a test fails as it did":    {Failed: []string{"Test/before", "Test"}},
		"only the parent still did": {Failed: []string{"Test"}},
	} {
		if got := b.failedOnlyHere(run); len(got) > 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	var both execution
	both.add(late)
	both.add(flaky)
	if row := b.classify(result{}, []string{unit}, both); row.Outcome != outcomeCrashed || row.Test != "Test/p" || row.Detail != "a late call" {
		t.Errorf("both runs: %+v", row)
	}
}

// Any failure that the baseline did not have, a nondeterministic unit's too,
// means that the chunk left out setup, so its kill does not stand. A failure
// that the baseline had says nothing.
func TestStands(t *testing.T) {
	const judges, varies, fails = "TestA/judges", "TestA/varies", "TestB/fails"
	b := baseline{
		rows:     records{judges: {}, varies: {}, fails: {Kind: "violation"}},
		excluded: map[string]exclusion{varies: nondeterministic, fails: "failing violation"},
		failed:   []string{"TestB", fails, "TestB/setup"},
	}
	for name, tc := range map[string]struct {
		status string
		unit   string
		failed []string
		want   bool
	}{
		"nothing fails":                {want: true},
		"the run does not end":         {status: "timeout"},
		"a judging unit fails":         {unit: judges, failed: []string{"TestA", judges}},
		"a nondeterministic unit does": {unit: varies, failed: []string{"TestA", varies}},
		"a unit fails as before":       {unit: fails, failed: []string{"TestB", fails}, want: true},
		"a test fails outside units":   {failed: []string{"TestA"}},
		"one fails there as before":    {failed: []string{"TestB", "TestB/setup"}, want: true},
	} {
		run := execution{Status: tc.status, Records: records{judges: {}, varies: {}}, Failed: tc.failed}
		if tc.unit != "" {
			run.Records[tc.unit] = evidence.Record{Kind: "violation"}
		}
		if got := b.stands(run); got != tc.want {
			t.Errorf("%s: stands %t", name, got)
		}
	}
}

// A test that fails with no mutant active and that the mutant sends into an
// endless loop blocks the mutant, and no later chunk runs, though one would
// kill it.
func TestChunksStopAtABlocker(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{
		"p.go": `package p

func Next(n int) int {
	if n > 0 {
		for n == 0 {
		}
		return n + 1
	}
	return 0
}
`,
		"p_test.go": `package p

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func check(t *testing.T, id string, want int, histories goracle.Histories[int]) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: id, Law: goracle.Law{Statement: "Next is right.", Authority: "chunks fixture", Limits: "One number."}, Owns: []string{"p.go"},
		Histories: histories,
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "next", Value: want}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("next", Next(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}

func TestFails(t *testing.T) { check(t, "fails", 1, goracle.Enumerated[int]{Cases: []int{0}}) }

func TestJudges(t *testing.T) {
	check(t, "judges", 0, goracle.Generated[int]{Arbitrary: gen.Constant(-2), Runs: 1, FixedSeeds: []uint64{1}})
}
`,
	})
	out := filepath.Join(t.TempDir(), "out")
	code, output, r, _ := gapsIn(t, out, nil, "--package", dir, "--only", "p.go:4:5")
	b, err := os.ReadFile(filepath.Join(out, "test-output.log"))
	if code != 0 || err != nil || len(r.Results) != 1 {
		t.Fatalf("exit %d, %v, %+v\n%s", code, err, r.Results, output)
	}
	if row := r.Results[0]; row.Outcome != outcomeBlocked || strings.Count(string(b), "=== p.go:4:5 ") != 1 {
		t.Errorf("%+v\n%s", row, b)
	}
}
