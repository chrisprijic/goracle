package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// judging is testdata/upstream/judging.json, which README.md there describes.
type judging struct {
	Limits struct {
		UnitWork   [][2]uint64
		MutantWork []recordedBudget
		Backstop   [][3]float64
		MutantMs   int64
	}
	Cases []judgingCase
}

type recordedBudget struct {
	most   []uint64
	budget uint64
}

func (r *recordedBudget) UnmarshalJSON(b []byte) error {
	return json.Unmarshal(b, &[]any{&r.most, &r.budget})
}

// judgingCase is one mutant, how each of its owners ran, and what upstream
// decided.
type judgingCase struct {
	Mutant struct{ Operator, Original, Evidence, Outside string }
	// Listed is absent when an owner lists the mutant's code.
	Listed   *bool
	Authored bool
	Tests    []judgingTest
	Want     decision
}

type judgingTest struct {
	Name, File string
	Route      route.Route
	Reaches    bool
	Ratio      float64
	// Second and Run hold what differs from First in the second unmutated
	// run and in the mutant's.
	First, Second, Run ran
}

type ran struct {
	Observed string
	Calls    uint64
	Infected bool
	Clocked  bool
	Operands []int
	Law, End string
}

// decision is what a report says of a mutant, as far as both sides have it.
type decision struct {
	Outcome, Class, Detected string
	By, Laws                 []string
	RandomAlso               bool
	Changed                  []string
	Bound, Worked            string
	Wanted, InfectedBy       string
	Operands                 []string
	BlockedBy, FailedBy      []string
	Ordinary                 bool
}

// accepted are the differences from the recording that the Go judge keeps
// on purpose, each with its reason. Every one must occur. keep changes
// upstream's decision into the one that Go owes, from the case alone, and
// reports whether the difference applies.
var accepted = []struct {
	reason string
	keep   func(c judgingCase, want *decision) bool
}{
	{"a mutant that no owner judges is indeterminate, or waits for its failing owners, without a run that could show a timeout, and an authored one is no exception", func(c judgingCase, want *decision) bool {
		owes, ok := c.unjudged()
		if !ok || reflect.DeepEqual(*want, owes) {
			return false
		}
		*want = owes
		return true
	}},
	{"a test that broke a law and was then cut is named once, with its laws in the order it broke them", func(c judgingCase, want *decision) bool {
		once := slices.Compact(slices.Clone(want.By))
		if len(once) == len(want.By) {
			return false
		}
		var laws []string
		for _, t := range c.Tests {
			for _, law := range t.broke() {
				if slices.Contains(once, t.Name) && slices.Contains(want.Laws, law) && !slices.Contains(laws, law) {
					laws = append(laws, law)
				}
			}
		}
		want.By, want.Laws = once, laws
		return true
	}},
	{"a Go gap names the tests whose timeout or cut left it open", func(c judgingCase, want *decision) bool {
		if _, ok := c.unjudged(); ok || !slices.Contains([]string{"timeout", "indeterminate"}, cmp.Or(want.Detected, want.Class, want.Outcome)) {
			return false
		}
		for _, t := range c.Tests {
			if !t.openEnded() {
				continue
			}
			want.By = append(want.By, t.Name)
			if law := cutLaws[t.Run.over(t.First).End]; law != "" && !slices.Contains(want.Laws, law) {
				want.Laws = append(want.Laws, law)
			}
		}
		return len(want.By) > 0
	}},
	{"a Go result keeps the changes, infection and operands of its run on every outcome, where upstream's keeps each for the one class it explains", func(c judgingCase, want *decision) bool {
		if want.Outcome == "blocked" {
			return false
		}
		var changed, operands []string
		infected := ""
		for _, t := range c.Tests {
			if t.leftOut() || !t.Reaches && !c.Authored {
				continue
			}
			if t.Run.over(t.First).Observed != t.First.over(t.First).Observed {
				changed = append(changed, t.Name)
			}
			if c.Authored {
				continue
			}
			if t.First.Infected {
				infected = cmp.Or(infected, t.Name)
			}
			if pair := t.First.pair(); pair != "" && !slices.Contains(operands, pair) {
				operands = append(operands, pair)
			}
		}
		before := *want
		if len(want.Changed) == 0 {
			want.Changed = changed
		}
		if len(want.Operands) == 0 {
			want.Operands = operands
		}
		want.InfectedBy = cmp.Or(want.InfectedBy, infected)
		return !reflect.DeepEqual(before, *want)
	}},
}

// cutLaws are the laws that a cut fails, by how the run ended.
var cutLaws = map[string]string{"spin": "bounded work", "idle": "no progress"}

// over is the run that differs from first in what t holds.
func (r ran) over(first ran) ran {
	return ran{
		Observed: cmp.Or(r.Observed, first.Observed, "a"), Calls: cmp.Or(r.Calls, first.Calls, 100),
		Infected: r.Infected || first.Infected, Clocked: r.Clocked || first.Clocked,
		Operands: first.Operands, Law: cmp.Or(r.Law, first.Law), End: cmp.Or(r.End, first.End),
	}
}

func (t judgingTest) leftOut() bool {
	first, second := t.First.over(t.First), t.Second.over(t.First)
	return first.Law != "" || first.End != "" || first.Observed != second.Observed
}

// broke lists the laws the test broke in the mutant's run, in order.
func (t judgingTest) broke() []string {
	run := t.Run.over(t.First)
	if run.Law == "" && run.End == "" {
		return []string{"work bound"}
	}
	return []string{run.Law, cutLaws[run.End]}
}

// openEnded reports whether the test's end in the mutant's run decides
// nothing: a timeout, any cut of a test left out, or a cut at the work limit
// that a clock could explain.
func (t judgingTest) openEnded() bool {
	first, second, run := t.First.over(t.First), t.Second.over(t.First), t.Run.over(t.First)
	switch run.End {
	case "timeout":
		return true
	case "spin":
		return t.leftOut() || first.Calls != second.Calls || first.Clocked || run.Clocked
	case "idle":
		return t.leftOut()
	}
	return false
}

// pair is the operands as a report shows them.
func (r ran) pair() string {
	if r.Operands == nil {
		return ""
	}
	return fmt.Sprintf("` %d ` and ` %d `", r.Operands[0], r.Operands[1])
}

// unjudged is what Go decides of a mutant that some owner reached and none
// judges.
func (c judgingCase) unjudged() (d decision, ok bool) {
	passing := map[string]bool{}
	for _, t := range c.Tests {
		if !t.leftOut() {
			return d, false
		}
		ok = ok || t.Reaches || c.Authored
		if t.First.Law == "" && t.First.End == "" {
			passing[t.File] = true
		}
	}
	var held []string
	for _, t := range c.Tests {
		if (t.First.Law != "" || t.First.End != "") && (t.Reaches || c.Authored || !passing[t.File]) {
			held = append(held, t.Name)
		}
	}
	switch {
	case c.Listed != nil && !*c.Listed:
		return decision{Outcome: "uncovered", Class: "indeterminate", Detected: "indeterminate", FailedBy: held, Ordinary: true}, ok
	case len(held) > 0:
		return decision{Outcome: "blocked", BlockedBy: held}, ok
	}
	return decision{Outcome: "survived", Class: "indeterminate", Ordinary: true}, ok
}

// execution is the run of the case's tests that of picks.
func (c judgingCase) execution(of func(judgingTest) ran) execution {
	x := execution{Records: records{}, Verdicts: map[string][]evidence.Record{}}
	for i, t := range c.Tests {
		r := of(t).over(t.First)
		rec := evidence.Record{
			Key: evidence.Key{File: t.File, Test: t.Name}, Seq: uint64(i + 1), Route: t.Route, Digest: r.Observed,
			Work: r.Calls, Clocked: r.Clocked, Ratio: uint64(t.Ratio*100 + 0.5),
		}
		// An authored mutant has no site, so no run records one.
		if !c.Authored {
			rec.Hits, rec.Infected = map[string]bool{"m": t.Reaches}, map[string]bool{"m": r.Infected}
		}
		if r.Operands != nil && !c.Authored {
			rec.Operands = map[string][]string{"m": {r.pair()}}
		}
		if r.Law != "" {
			rec.Kind, rec.Law = "violation", r.Law
			x.Verdicts[t.Name] = []evidence.Record{rec}
		}
		switch r.End {
		case "driver", "timeout":
			rec.Kind, rec.Law = r.End, ""
		case "spin":
			rec.Kind, rec.Law, rec.Cut = "violation", "bounded work", true
		case "idle":
			rec.Kind, rec.Law = "violation", "no progress"
		}
		x.Records[t.Name] = rec
	}
	return x
}

// decide judges the case as the check does.
func (c judgingCase) decide() decision {
	b := compareRuns(c.execution(func(t judgingTest) ran { return t.First }), c.execution(func(t judgingTest) ran { return t.Second }))
	for name := range b.excluded {
		delete(b.work, name)
	}
	m := mutation{ID: "m", Operator: c.Mutant.Operator, Original: c.Mutant.Original, Evidence: c.Mutant.Evidence, Outside: c.Mutant.Outside}
	if c.Authored {
		m.Operator, m.patch = "authored", []byte("package p")
	}
	var g ownershipGraph = owned(true)
	if c.Listed != nil && !*c.Listed {
		g = reachedOnly{}
	}
	row, reached := b.targets(g, m)
	if len(reached) > 0 {
		row = b.classify(row, reached, c.execution(func(t judgingTest) ran { return t.Run }))
	}
	row = row.settle()
	d := decision{
		Outcome: row.Outcome, Class: row.Class, Detected: row.Detected, By: row.By, Laws: row.Laws, RandomAlso: row.RandomAlso,
		Changed: row.Changed, Wanted: row.Wanted, InfectedBy: row.InfectedBy, BlockedBy: row.BlockedBy, FailedBy: row.FailedBy, Operands: row.Operands, Ordinary: row.ordinary(),
	}
	if row.Work != nil {
		d.Bound, d.Worked = row.Work.Bound, row.Work.Test
	}
	return d
}

// readJudging reads the recording, or a larger one that GORACLE_JUDGING
// names.
func readJudging(t *testing.T) (file judging) {
	buf, err := os.ReadFile(cmp.Or(os.Getenv("GORACLE_JUDGING"), "testdata/upstream/judging.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(buf, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 || len(file.Limits.UnitWork) == 0 || len(file.Limits.MutantWork) == 0 || len(file.Limits.Backstop) == 0 {
		t.Fatal("the recording is empty")
	}
	return file
}

// The work and time limits of a mutant's run are upstream's.
func TestUpstreamLimits(t *testing.T) {
	limits := readJudging(t).Limits
	for _, l := range limits.UnitWork {
		if got := (baseline{most: map[string]uint64{"a": l[0]}}).unitLimit(); got != l[1] {
			t.Errorf("a unit's limit after %d operations is %d, upstream %d", l[0], got, l[1])
		}
	}
	for _, l := range limits.MutantWork {
		most, files := map[string]uint64{}, map[string]bool{}
		for i, n := range l.most {
			file := fmt.Sprint(i)
			most[file], files[file] = n, true
		}
		if got := (baseline{most: most}).budget(files); got != l.budget {
			t.Errorf("a mutant's budget over files of %d operations is %d, upstream %d", l.most, got, l.budget)
		}
	}
	for _, l := range limits.Backstop {
		if got := backstop(time.Duration(l[0])*time.Millisecond, time.Duration(l[1]*float64(time.Second))); got != time.Duration(l[2])*time.Millisecond {
			t.Errorf("the backstop of a %vms hang limit and %vs is %s, upstream %vms", l[0], l[1], got, l[2])
		}
	}
	if got := mutantLimit(0); got != time.Duration(limits.MutantMs)*time.Millisecond {
		t.Errorf("a fast suite's mutant has %s, upstream %dms", got, limits.MutantMs)
	}
}

// The Go judge decides each recorded case as upstream does, but for the
// accepted differences.
func TestUpstreamJudging(t *testing.T) {
	file := readJudging(t)
	occurred := make([]bool, len(accepted))
	for i, c := range file.Cases {
		want, got := c.Want, c.decide()
		for j, a := range accepted {
			occurred[j] = a.keep(c, &want) || occurred[j]
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("case %d:\n     got %+v\nupstream %+v\nfor %+v", i, got, want, c)
		}
	}
	for i, a := range accepted {
		if !occurred[i] {
			t.Errorf("an accepted difference no longer occurs; remove it: %s", a.reason)
		}
	}
}
