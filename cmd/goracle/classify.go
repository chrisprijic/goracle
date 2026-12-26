package main

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/route"
)

type records = map[string]evidence.Record

type execution struct {
	Records records
	// Verdicts are the verdicts each unit wrote when it accepted them, by
	// test name.
	Verdicts    map[string][]evidence.Record
	Status, Log string
	// Cause is the wall limit that ended a run whose Status is timeout, and
	// Running the unit it ended, if one was running.
	Cause, Running string
	Failed         []string
	// Printed holds the first line each test printed, when the process
	// failed.
	Printed map[string]string
	// Startup holds the sites reached outside every unit.
	Startup map[string]bool
	// Untracked means the run read an input outside the fingerprint, or left
	// no action log to show what it read.
	Untracked bool
}

type baseline struct {
	findings []evidence.Record
	rows     records
	excluded map[string]string
	// work is the work of each counted unit: one that ran alike in both
	// instrumented passes, with no clock.
	work map[string]uint64
	// most is the most work any unit of each test file did in either
	// instrumented pass, clocked or not.
	most map[string]uint64
	// schedule selects the tests the instrumented passes ran.
	schedule string
	// first is the first instrumented pass, which a mutant's selection of
	// tests must reproduce.
	first     execution
	untracked bool
	seconds   [2]float64 // each instrumented pass's time
}

// compareRuns sets aside each test that failed in the first instrumented
// pass or ran differently in the second, and keeps the work of each that
// ran alike with no clock.
func compareRuns(first, second execution) baseline {
	b := baseline{rows: maps.Clone(first.Records), first: first, excluded: map[string]string{}, work: map[string]uint64{}, most: map[string]uint64{}}
	for _, x := range []execution{first, second} {
		for _, rec := range x.Records {
			b.most[rec.File] = max(b.most[rec.File], rec.Work)
		}
	}
	for name, a := range first.Records {
		z, ok := second.Records[name]
		switch {
		case a.Kind != "":
			b.excluded[name] = "failing " + a.Kind
		case !ok || z.Key != a.Key || z.Kind != "" || a.Digest != z.Digest || a.Route != z.Route || !slices.Equal(a.Owns, z.Owns):
			b.excluded[name] = "nondeterministic"
		case a.Work == z.Work && !a.Clocked && !z.Clocked:
			b.work[name] = a.Work
		}
	}
	for name, z := range second.Records {
		if _, ok := b.rows[name]; !ok {
			b.rows[name] = z
			b.excluded[name] = "nondeterministic"
		}
	}
	return b
}

// production are the routes on which a rise in work is a verdict.
var production = []route.Route{route.Case, route.FixedHistory, route.FixedSeed, route.RandomSeed}

// workFloor is the least work limit and work budget.
const workFloor = 100000

// unitLimit is where each unit of a mutant's run stops: 100 times the most
// work of any unit of the package, since one process runs the package.
func (b baseline) unitLimit() uint64 {
	limit := uint64(workFloor)
	for _, most := range b.most {
		limit = max(limit, 100*most)
	}
	return limit
}

// budget is the work that a mutant's units share: 10 times the most work of
// a unit of each of the files, those where an owner reached the mutant.
func (b baseline) budget(files map[string]bool) uint64 {
	sum := uint64(0)
	for file := range files {
		sum += 10 * b.most[file]
	}
	return max(sum, workFloor)
}

type ownershipGraph interface {
	Owns([]string, string, string) bool
	Lists([]string, string, string) bool
}

// targets returns the mutant's row with its owners, whether one lists it,
// and the owners that reached its site, which plan its run and are compared
// in it. An authored mutant records no reach, so every owner reached it. A
// mutant that no owner reached, or that no owner judges, is decided without
// a run. While no reaching owner judges, the failing owners that reached it
// hold it, and so do those of a test file with no passing test, whose reach
// says nothing of what the file would judge.
func (b baseline) targets(g ownershipGraph, m mutation) (row result, reached []string) {
	row.mutation = m
	if m.authored() && m.patch == nil {
		row.Outcome = "does-not-apply"
		return
	}
	passing := map[string]bool{}
	for name, r := range b.rows {
		if !failing(b.excluded[name]) {
			passing[r.File] = true
		}
	}
	judges, compared := false, false
	for _, name := range names(b.rows) {
		r := b.rows[name]
		if !g.Owns(r.Owns, m.File, m.Function) {
			continue
		}
		row.Owners = append(row.Owners, name)
		row.listed = row.listed || g.Lists(r.Owns, m.File, m.Function)
		why := b.excluded[name]
		judges = judges || why == ""
		reaches := r.Kind != "broken" && (m.authored() || r.Hits[m.ID])
		if reaches {
			reached = append(reached, name)
		}
		switch {
		case failing(why):
			if reaches || !passing[r.File] {
				row.BlockedBy = append(row.BlockedBy, name)
			}
		case reaches && why == "":
			compared = true
		}
	}
	if compared {
		row.BlockedBy = nil
	}
	switch {
	case len(row.Owners) == 0:
		row.Outcome = "uncovered"
	case judges && len(reached) > 0:
		return row, reached
	case len(reached) > 0:
		// Only owners left out reached it.
		row.Outcome, row.Class = "survived", "indeterminate"
	default:
		row.Outcome = "unreached"
	}
	return row, nil
}

// settle gives a judged row what its owners owe it. A kill stands. Anything
// else of a mutant that no owner lists is uncovered, a warning that keeps
// its class, its judged outcome as detectedOutcome, and the failing owners
// that held it as failedBy. Anything else of a listed mutant that failing
// owners hold is blocked.
func (row result) settle() result {
	switch {
	case row.Outcome == "killed" || len(row.Owners) == 0:
		row.BlockedBy = nil
	case !row.listed:
		row.Detected, row.Outcome = row.category(), "uncovered"
		row.FailedBy, row.BlockedBy = row.BlockedBy, nil
	case len(row.BlockedBy) > 0:
		return result{mutation: row.mutation, Outcome: "blocked", Owners: row.Owners, BlockedBy: row.BlockedBy}
	}
	return row
}

// ordinary reports whether --ordinary runs the ordinary tests against the
// settled row: a survivor, the only outcome with a class, or an unreached
// mutant, listed or uncovered.
func (row result) ordinary() bool {
	return row.Class != "" || row.Outcome == "unreached" || row.Detected == "unreached"
}

// selection is the top-level tests a mutant's run needs, or nil when it
// needs the baseline's whole schedule: those with a unit that the test file
// of an owner declares. Upstream starts each file at its first test that
// reached the mutant (check.mjs lines 3120 to 3146), and a mutant can then
// fail a test only because an earlier one did not set the state it reads. An
// authored mutant and a site that startup reached can change any test, so
// they need all.
func (b baseline) selection(g *ownership.Graph, row result) []string {
	if row.authored() || b.first.Startup[row.ID] {
		return nil
	}
	owners, kept := map[string]bool{}, map[string]bool{}
	for _, name := range row.Owners {
		root, _, _ := strings.Cut(name, "/")
		owners[root] = true
	}
	for name := range b.first.Records {
		root, _, _ := strings.Cut(name, "/")
		for owner := range owners {
			if g.SharesFile(root, owner) {
				kept[root] = true
			}
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return names(kept)
}

// reproduces reports whether x, a run of the kept tests with no mutant
// active, gave each of their units the observations, result, work, reach
// and infections of the first pass (check.mjs lines 3147 to 3159). A test
// left out may have set state that a kept one reads. The state can leave
// the observations alone and still decide whether a mutant changes a
// value, as an input of -1 or 0 does for n > 0 and n >= 0.
func (b baseline) reproduces(kept []string, x execution) bool {
	for name, want := range b.first.Records {
		root, _, _ := strings.Cut(name, "/")
		got, ok := x.Records[name]
		if slices.Contains(kept, root) && (!ok || got.Key != want.Key || got.Digest != want.Digest || got.Kind != want.Kind || got.Work != want.Work ||
			!maps.Equal(got.Hits, want.Hits) || !maps.Equal(got.Infected, want.Infected)) {
			return false
		}
	}
	return x.Status == ""
}

func above(after, before, ratio uint64) bool {
	a, b := bits.Mul64(after, 100)
	x, y := bits.Mul64(before, ratio)
	return a > x || a == x && b > y
}

func (b baseline) classify(row result, reached []string, run execution) result {
	type verdict struct{ name, law, detail string }
	groups := map[string][]verdict{}
	var rise *work
	var missing []string
	// fail adds the failure that a, a record of the unit name, shows to its
	// outcome's group. A property's units keep their routes, so a record of
	// another route than base, the unit's baseline record, is another unit
	// that took its name. A custom unit registers routes as it runs.
	fail := func(name string, base, a evidence.Record) {
		outcome := "crashed"
		switch {
		case base.Comparison != "custom" && a.Route != base.Route:
			outcome = "unregistered-kill"
		case a.Kind == "timeout":
			outcome = "timeout"
		case a.Route == route.Calibration:
			outcome = "framework-error"
			a.Law = ""
		case a.Kind == "violation":
			switch {
			case a.Route == route.RandomSeed:
				outcome = "random-only-kill"
			case a.Route != route.FixedHistory && a.Route != route.FixedSeed && a.Route != route.Case:
				outcome = "unregistered-kill"
			case a.Law == "reach agreement":
				outcome = "agreement-only-kill"
			default:
				outcome = "killed"
			}
		}
		msg, _, _ := strings.Cut(a.Detail, "\nreplay:")
		groups[outcome] = append(groups[outcome], verdict{name, a.Law, msg})
	}
	// A cut decides only by a count that no clock could move: the unit's
	// baseline runs agreed with no clock and the mutant's run read none. A
	// cut or a deadlock that a unit left out of judging made decides nothing
	// either. Either is a gap that ranks as a timeout, and the mutant is
	// indeterminate unless a kill decides.
	gap := func(a evidence.Record) {
		cause := "spin"
		if !a.Cut {
			cause = "no progress"
		}
		groups["timeout"] = append(groups["timeout"], verdict{a.Test, a.Law, cause})
	}
	// Each counted unit's work is charged in the order the units ran, unless a
	// clock or a wall limit could explain it. The unit whose charge passes
	// the budget fails bounded work, and neither its own records nor any
	// later unit's count (check.mjs lines 2855 to 2866 and 3416 to 3436).
	files := map[string]bool{}
	for _, name := range reached {
		files[b.rows[name].File] = true
	}
	budget := b.budget(files)
	units := slices.SortedFunc(maps.Values(run.Records), func(x, y evidence.Record) int { return cmp.Compare(x.Seq, y.Seq) })
	end, spent := uint64(math.MaxUint64), uint64(0)
	for _, a := range units {
		if _, counted := b.work[a.Test]; !counted || !files[a.File] || a.Key != b.rows[a.Test].Key || a.Clocked || a.Kind == "timeout" {
			continue
		}
		if spent += a.Work; spent > budget {
			end = a.Seq
			a.Kind, a.Law, a.Detail = "violation", "bounded work", fmt.Sprintf("the mutant's units did %d operations, past its budget of %d", spent, budget)
			fail(a.Test, b.rows[a.Test], a)
			break
		}
	}
	// Every owner that judges, reached or not, judges the run by its
	// failures, since it can read what a reaching one saved, as every test
	// of upstream's owner files does. Only a reaching one is compared for
	// changes, work and infection.
	compared := false
	var cutBy []string // the failing owners that a cut or deadlock ended
	for _, name := range row.Owners {
		// A unit of another file or label can take the baseline unit's test
		// name in the mutant's run. It is another unit.
		base := b.rows[name]
		a, ok := run.Records[name]
		if ok && a.Seq >= end {
			continue
		}
		reaches := slices.Contains(reached, name)
		// A unit left out judges nothing, and its work counts nowhere. It
		// can still end short: its timeout is a gap, as any unit's is, and so
		// is its cut or deadlock.
		if why := b.excluded[name]; why != "" {
			switch {
			case !ok || a.Key != base.Key:
			case a.Kind == "timeout":
				fail(name, a, a)
			case a.Cut || a.Kind == "violation" && a.Law == "no progress":
				gap(a)
				if failing(why) {
					cutBy = append(cutBy, name)
				}
			}
			continue
		}
		compared = compared || reaches
		// A verdict that a unit wrote as it accepted it counts even when a
		// cut, a hang or the end of its process came after it, as
		// upstream's early rows do (oracle-gaps/check.mjs lines 170 to 190).
		// The unit's final violation of the same law stands for it on the
		// same route, and lends it the counterexample on another.
		for _, v := range run.Verdicts[name] {
			if v.Key != base.Key {
				continue
			}
			if !a.Cut && a.Key == v.Key && a.Kind == v.Kind && a.Law == v.Law {
				if a.Route == v.Route {
					continue
				}
				v.Detail = a.Detail
			}
			fail(name, base, v)
		}
		if !ok || a.Key != base.Key {
			if reaches {
				missing = append(missing, name)
			}
			continue
		}
		before, counted := b.work[name]
		if reaches && !row.authored() && a.Kind == "" && !a.Clocked && counted && slices.Contains(production, a.Route) && a.Work > before {
			if rise == nil {
				bound := uint64(100)
				if before > 0 {
					bound = (100*a.Work - 1) / before
				}
				rise = &work{name, before, a.Work, fmt.Sprintf("%d.%02d", bound/100, bound%100)}
			}
			if base.Ratio > 0 && above(a.Work, before, base.Ratio) {
				a.Kind, a.Law, a.Detail = "violation", "work bound", fmt.Sprintf("%d operations became %d", before, a.Work)
			}
		}
		switch {
		case a.Cut && (!counted || a.Clocked):
			gap(a)
		case a.Kind != "":
			fail(name, base, a)
		}
		if !reaches {
			continue
		}
		if a.Digest != base.Digest {
			row.Changed = append(row.Changed, name)
		}
		if base.Infected[row.ID] && row.InfectedBy == "" {
			row.InfectedBy = name
		}
		for _, pair := range base.Operands[row.ID] {
			if len(row.Operands) < 3 && !slices.Contains(row.Operands, pair) {
				row.Operands = append(row.Operands, pair)
			}
		}
	}
	// A failing owner that ended short blocks the mutant by itself, unless a
	// kill decides, whoever else reached the site.
	if len(cutBy) > 0 {
		row.BlockedBy = cutBy
	}
	// The per-test limit is the backstop to the report, and the mutant limit
	// is out of time.
	if run.Status == "timeout" && end == math.MaxUint64 {
		groups["timeout"] = append(groups["timeout"], verdict{name: run.Running, detail: run.Cause})
	}
	for _, kind := range []string{"killed", "timeout", "agreement-only-kill", "random-only-kill", "unregistered-kill", "crashed", "framework-error"} {
		vs := groups[kind]
		if len(vs) == 0 {
			continue
		}
		row.Outcome = kind
		if kind == "timeout" && vs[0].law != "" {
			row.Outcome, row.Class = "survived", "indeterminate"
		}
		if kind == "killed" {
			row.RandomAlso = len(groups["random-only-kill"]) > 0
		}
		row.Test, row.Law, row.Detail = vs[0].name, vs[0].law, vs[0].detail
		for _, v := range vs {
			if v.name != "" && !slices.Contains(row.By, v.name) {
				row.By = append(row.By, v.name)
			}
			if v.law != "" && !slices.Contains(row.Laws, v.law) {
				row.Laws = append(row.Laws, v.law)
			}
		}
		return row
	}
	if len(missing) > 0 {
		row.Outcome, row.Detail = "setup-error", "missing evidence from "+strings.Join(missing, ", ")
		return row
	}
	if run.Status != "" && end == math.MaxUint64 {
		row.Outcome, row.Detail = "crashed", run.Log
		return row
	}
	row.Outcome = "survived"
	comparison := row.Operator == "binary-swap" && slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, row.Original)
	switch {
	case len(row.Changed) > 0:
		row.Class, row.Test = "not-judged", row.Changed[0]
	case !compared:
		// Only owners left out reached it.
		row.Class = "indeterminate"
	case row.authored():
		row.Class = "not-observed"
	case rise != nil:
		row.Class, row.Work = "extra-work", rise
	case row.Evidence == "dead code":
		row.Class = "dead-code"
	case row.Outside != "":
		row.Class = "outside-annotation"
	case unmeasured[row.Operator] || row.Operator == "binary-swap" && !comparison:
		row.Class = "not-distinguished"
	case (row.Operator == "if-true" || row.Operator == "if-false") && row.InfectedBy == "":
		row.Class = "branch-never-taken"
		row.Wanted = fmt.Sprint(row.Operator == "if-false")
	case comparison && row.InfectedBy == "":
		row.Class = "not-infected"
	default:
		row.Class = "not-observed"
	}
	return row
}

// The operators whose infection no site measures, since each changes a value
// only on some inputs: upstream's loop-false, value-undefined, field-drop,
// delete-call and return-undefined, and a logical binary-swap. Every other
// operator records where it infects: an if where the condition took the
// other outcome, a comparison where its operators disagree, and the rest
// wherever they change the value.
var unmeasured = map[string]bool{"loop-false": true, "value-zero": true, "field-drop": true, "delete-call": true, "return-zero": true}
