package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// upstreamCommit is the TanStack Oracles commit that the judge is compared
// with. To move it, change it here and make the test pass.
const upstreamCommit = "a554455eb75338eaf9d2fd482b9fdd1b1e9a0711"

// judging is what testdata/upstream/judge.mjs prints, which README.md there
// describes.
type judging struct {
	Limits struct {
		UnitWork   [][2]uint64
		MutantWork []mutantBudget
		Backstop   [][3]float64
		MutantMs   int64
	}
	Cases []judgingCase
}

type mutantBudget struct {
	most   []uint64
	budget uint64
}

func (r *mutantBudget) UnmarshalJSON(b []byte) error {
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
	Outcome, Class, Detected outcome
	By, Laws                 []string
	RandomAlso               bool
	Changed                  []string
	Bound, Worked            string
	Wanted, InfectedBy       string
	Operands                 []string
	BlockedBy, FailedBy      []string
	Ordinary                 bool
}

// accepted are the differences from upstream that the Go judge keeps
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
		if _, ok := c.unjudged(); ok || !slices.Contains([]outcome{"timeout", "indeterminate"}, cmp.Or(want.Detected, want.Class, want.Outcome)) {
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

// upstreamCheckout returns a checkout of upstream's gap check at ref, a
// commit or a branch. A commit's never changes, so it stays in the user's
// cache directory for later runs.
func upstreamCheckout(t *testing.T, ref string) (string, error) {
	root, commit := t.TempDir(), len(ref) == 40 && strings.Trim(ref, "0123456789abcdef") == ""
	if commit {
		user, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(user, "goracle-upstream")
		if _, err := os.Stat(filepath.Join(root, ref)); err == nil {
			return filepath.Join(root, ref), nil
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return "", err
		}
	}
	fetched, err := os.MkdirTemp(root, "fetch-")
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"remote", "add", "origin", "https://github.com/TanStack/oracles"},
		{"sparse-checkout", "set", "packages/oracles/oracle-gaps"},
		{"fetch", "--quiet", "--depth=1", "--filter=blob:none", "origin", ref},
		{"checkout", "--quiet", "FETCH_HEAD"},
		{"log", "-1", "--format=%H of %cs"},
	} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.WaitDelay = fetched, time.Second
		// Under a Git hook, GIT_DIR would point these at this repository.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", errors.Join(fmt.Errorf("git %s: %w\n%s", args[0], err, out), os.RemoveAll(fetched))
		}
		if len(out) > 0 {
			t.Logf("fetched upstream %s", out)
		}
	}
	if !commit {
		return fetched, nil
	}
	dir := filepath.Join(root, ref)
	if err := os.Rename(fetched, dir); err != nil {
		// Another run may have put it there first.
		if _, missing := os.Stat(dir); missing != nil {
			return "", errors.Join(err, os.RemoveAll(fetched))
		}
		return dir, os.RemoveAll(fetched)
	}
	return dir, nil
}

// upstream returns Node's path and a checkout of upstream. Without either it
// skips the test, but fails it in CI or when GORACLE_UPSTREAM asks for a
// commit or branch.
func upstream(t *testing.T) (node, dir string) {
	t.Helper()
	ref := os.Getenv("GORACLE_UPSTREAM")
	node, err := exec.LookPath("node")
	if err == nil {
		dir, err = upstreamCheckout(t, cmp.Or(ref, upstreamCommit))
	}
	if err != nil {
		if ref != "" || os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skipf("not compared with upstream, which needs Node, Git and one fetch: %v", err)
	}
	return node, dir
}

// judgeUpstream has upstream judge the generated cases.
func judgeUpstream(t *testing.T) (file judging) {
	node, dir := upstream(t)
	cmd := exec.Command(node, "testdata/upstream/judge.mjs", dir, cmp.Or(os.Getenv("GORACLE_UPSTREAM_CASES"), "10000"))
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("judge.mjs on %s: %v", dir, err)
	}
	if err := json.Unmarshal(out, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 || len(file.Limits.UnitWork) == 0 || len(file.Limits.MutantWork) == 0 || len(file.Limits.Backstop) == 0 {
		t.Fatal("upstream judged nothing")
	}
	return file
}

// The Go judge has upstream's limits, and decides each generated case as
// upstream does, but for the accepted differences.
func TestUpstreamJudging(t *testing.T) {
	file := judgeUpstream(t)
	t.Run("limits", func(t *testing.T) { compareLimits(t, file) })
	t.Run("cases", func(t *testing.T) { compareCases(t, file) })
}

func compareLimits(t *testing.T, file judging) {
	limits := file.Limits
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

func compareCases(t *testing.T, file judging) {
	occurred, differ := make([]bool, len(accepted)), 0
	for i, c := range file.Cases {
		want, got := c.Want, c.decide()
		for j, a := range accepted {
			occurred[j] = a.keep(c, &want) || occurred[j]
		}
		if reflect.DeepEqual(got, want) {
			continue
		}
		if differ++; differ <= 5 {
			t.Errorf("case %d:\n     got %+v\nupstream %+v\nfor %+v", i, got, want, c)
		}
	}
	if differ > 0 {
		t.Errorf("%d of %d cases differ from upstream", differ, len(file.Cases))
	}
	for i, a := range accepted {
		if !occurred[i] {
			t.Errorf("an accepted difference no longer occurs; remove it: %s", a.reason)
		}
	}
}
