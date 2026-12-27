package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
