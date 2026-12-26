package main

import (
	"cmp"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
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

// production are the routes on which a rise in work is a verdict.
var production = []route.Route{route.Case, route.FixedHistory, route.FixedSeed, route.RandomSeed}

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

func above(after, before, ratio uint64) bool {
	a, b := bits.Mul64(after, 100)
	x, y := bits.Mul64(before, ratio)
	return a > x || a == x && b > y
}

// verdict is one failure of a mutant's run.
type verdict struct{ test, law, detail string }

// verdicts are the failures of a mutant's run, by the outcome each shows.
type verdicts map[string][]verdict

// ranked are the outcomes a failure can show, the one that decides first.
var ranked = []string{"killed", "timeout", "agreement-only-kill", "random-only-kill", "unregistered-kill", "crashed", "framework-error"}

// classify decides what happened to a mutant in its run: the first ranked
// failure, or else evidence the run left out, or else that it survived, with
// the class that says why.
func (b baseline) classify(row result, reached []string, run execution) result {
	owners, vs := row.Owners, verdicts{}
	// Neither the records of the unit that passed the budget nor any later
	// unit's count.
	over, spent := b.overBudget(reached, run)
	if spent {
		vs.add(b.rows[over.Test], over)
		owners, reached = run.startedBefore(over.Seq, owners), run.startedBefore(over.Seq, reached)
	}
	// A failing owner that ended short blocks the mutant by itself, unless a
	// kill decides, whoever else reached the site.
	if blockers := b.collectFailures(vs, row.mutation, owners, reached, run); len(blockers) > 0 {
		row.BlockedBy = blockers
	}
	row, extra, missing := b.compare(row, reached, run)
	// The per-test limit is the backstop to the report, and the mutant limit
	// is out of time.
	if run.Status == "timeout" && !spent {
		vs["timeout"] = append(vs["timeout"], verdict{test: run.Running, detail: run.Cause})
	}
	switch {
	case len(vs) > 0:
		return vs.decide(row)
	case len(missing) > 0:
		row.Outcome, row.Detail = "setup-error", "missing evidence from "+strings.Join(missing, ", ")
		return row
	case run.Status != "":
		row.Outcome, row.Detail = "crashed", run.Log
		return row
	}
	row.Outcome = "survived"
	switch {
	case len(row.Changed) > 0:
		row.Class, row.Test = "not-judged", row.Changed[0]
	case !slices.ContainsFunc(reached, func(name string) bool { return b.excluded[name] == "" }):
		// Only owners left out reached it.
		row.Class = "indeterminate"
	case extra != nil:
		row.Class, row.Work = "extra-work", extra
	default:
		row.Class = row.survivorClass(row.InfectedBy != "")
		if row.Class == "branch-never-taken" {
			row.Wanted = fmt.Sprint(row.Operator == "if-false")
		}
	}
	return row
}

// overBudget returns the unit whose work took the run past the budget that
// the mutant's units share, as a violation of bounded work. Each counted
// unit's work is charged in the order the units ran, unless a clock or a
// wall limit could explain it (check.mjs lines 2855 to 2866 and 3416 to
// 3436).
func (b baseline) overBudget(reached []string, run execution) (over evidence.Record, ok bool) {
	files := map[string]bool{}
	for _, name := range reached {
		files[b.rows[name].File] = true
	}
	budget, spent := b.budget(files), uint64(0)
	units := slices.SortedFunc(maps.Values(run.Records), func(x, y evidence.Record) int { return cmp.Compare(x.Seq, y.Seq) })
	for _, a := range units {
		if _, counted := b.work[a.Test]; !counted || !files[a.File] || a.Key != b.rows[a.Test].Key || a.Clocked || a.Kind == "timeout" {
			continue
		}
		if spent += a.Work; spent > budget {
			a.Kind, a.Law, a.Detail = "violation", "bounded work", fmt.Sprintf("the mutant's units did %d operations, past its budget of %d", spent, budget)
			return a, true
		}
	}
	return over, false
}

// startedBefore returns the names whose unit started before the one numbered
// seq, or left no record.
func (x execution) startedBefore(seq uint64, names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		a, ok := x.Records[name]
		return ok && a.Seq >= seq
	})
}

// collectFailures adds the failures of the owners' units to vs. Every owner
// that judges, reached or not, judges the run, since it can read what a
// reaching one saved, as every test of upstream's owner files does. The
// blockers are the owners failing with no mutant active that a cut or a
// deadlock ended.
func (b baseline) collectFailures(vs verdicts, m mutation, owners, reached []string, run execution) (blockers []string) {
	for _, name := range owners {
		// A unit of another file or label can take the baseline unit's test
		// name in the mutant's run. It is another unit.
		base := b.rows[name]
		a, ok := run.Records[name]
		ok = ok && a.Key == base.Key
		// A unit left out judges nothing, and its work counts nowhere. It
		// can still end short: its timeout is a gap, as any unit's is, and so
		// is its cut or deadlock.
		if why := b.excluded[name]; why != "" {
			switch {
			case !ok:
			case a.Kind == "timeout":
				vs.add(a, a)
			case a.Cut || a.Kind == "violation" && a.Law == "no progress":
				vs.addInconclusive(a)
				if failing(why) {
					blockers = append(blockers, name)
				}
			}
			continue
		}
		for _, v := range run.earlyVerdicts(base, a) {
			vs.add(base, v)
		}
		if !ok {
			continue
		}
		if extra := b.extraWork(m, a); extra != nil && base.Ratio > 0 && above(extra.After, extra.Before, base.Ratio) && slices.Contains(reached, name) {
			a.Kind, a.Law, a.Detail = "violation", "work bound", fmt.Sprintf("%d operations became %d", extra.Before, extra.After)
		}
		// A cut decides only by a count that no clock could move: the unit's
		// baseline runs agreed with no clock and the mutant's run read none.
		_, counted := b.work[name]
		switch {
		case a.Cut && (!counted || a.Clocked):
			vs.addInconclusive(a)
		case a.Kind != "":
			vs.add(base, a)
		}
	}
	return blockers
}

// earlyVerdicts returns the verdicts that base's unit wrote as it accepted
// them and that a, its final record, does not repeat. They count even when a
// cut, a hang or the end of its process came after them, as upstream's early
// rows do (oracle-gaps/check.mjs lines 170 to 190). The unit's final
// violation of the same law stands for one on the same route, in its own
// place after the others, and lends it the counterexample on another.
func (x execution) earlyVerdicts(base, a evidence.Record) (early []evidence.Record) {
	for _, v := range x.Verdicts[base.Test] {
		if v.Key != base.Key {
			continue
		}
		if !a.Cut && a.Key == v.Key && a.Kind == v.Kind && a.Law == v.Law {
			if a.Route == v.Route {
				continue
			}
			v.Detail = a.Detail
		}
		early = append(early, v)
	}
	return early
}

// compare adds to the row what the mutant changed in the units that reached
// it, whether or not one failed. It returns the first unit's extra work, and
// the units that left no record.
func (b baseline) compare(row result, reached []string, run execution) (_ result, extra *work, missing []string) {
	for _, name := range reached {
		if b.excluded[name] != "" {
			continue
		}
		base := b.rows[name]
		a, ok := run.Records[name]
		if !ok || a.Key != base.Key {
			missing = append(missing, name)
			continue
		}
		if extra == nil {
			extra = b.extraWork(row.mutation, a)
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
	return row, extra, missing
}

// extraWork is how much more work the passing unit a did than its baseline,
// or nil when it did no more, or when the count cannot be compared: a clock
// or an authored edit could explain it, or its route gives no verdict.
func (b baseline) extraWork(m mutation, a evidence.Record) *work {
	before, counted := b.work[a.Test]
	if m.authored() || !counted || a.Kind != "" || a.Clocked || a.Work <= before || !slices.Contains(production, a.Route) {
		return nil
	}
	bound := uint64(100)
	if before > 0 {
		bound = (100*a.Work - 1) / before
	}
	return &work{a.Test, before, a.Work, fmt.Sprintf("%d.%02d", bound/100, bound%100)}
}

// add records the failure a under its outcome, given base, the unit's
// baseline record.
func (vs verdicts) add(base, a evidence.Record) {
	outcome := outcomeOf(base, a)
	if outcome == "framework-error" {
		a.Law = ""
	}
	detail, _, _ := strings.Cut(a.Detail, "\nreplay:")
	vs[outcome] = append(vs[outcome], verdict{a.Test, a.Law, detail})
}

// addInconclusive records a cut or a deadlock that decides nothing, since a
// clock could explain it or its unit is left out of judging. It ranks as a
// timeout, and the mutant is indeterminate unless a kill decides.
func (vs verdicts) addInconclusive(a evidence.Record) {
	cause := "spin"
	if !a.Cut {
		cause = "no progress"
	}
	vs["timeout"] = append(vs["timeout"], verdict{a.Test, a.Law, cause})
}

// decide gives the row the first ranked outcome in vs, which holds a
// failure, with the tests and laws behind it.
func (vs verdicts) decide(row result) result {
	i := slices.IndexFunc(ranked, func(outcome string) bool { return len(vs[outcome]) > 0 })
	row.Outcome = ranked[i]
	first := vs[row.Outcome][0]
	row.Test, row.Law, row.Detail = first.test, first.law, first.detail
	for _, v := range vs[row.Outcome] {
		if v.test != "" && !slices.Contains(row.By, v.test) {
			row.By = append(row.By, v.test)
		}
		if v.law != "" && !slices.Contains(row.Laws, v.law) {
			row.Laws = append(row.Laws, v.law)
		}
	}
	switch {
	case row.Outcome == "killed":
		row.RandomAlso = len(vs["random-only-kill"]) > 0
	case row.Outcome == "timeout" && first.law != "":
		row.Outcome, row.Class = "survived", "indeterminate"
	}
	return row
}

// outcomeOf is the outcome that the failure a shows. A property's units keep
// their routes, so a record of another route than base, the unit's baseline
// record, is another unit that took its name. A custom unit registers routes
// as it runs.
func outcomeOf(base, a evidence.Record) string {
	switch {
	case base.Comparison != "custom" && a.Route != base.Route:
		return "unregistered-kill"
	case a.Kind == "timeout":
		return "timeout"
	case a.Route == route.Calibration:
		return "framework-error"
	case a.Kind != "violation":
		return "crashed"
	case a.Route == route.RandomSeed:
		return "random-only-kill"
	case !slices.Contains(production, a.Route):
		return "unregistered-kill"
	case a.Law == "reach agreement":
		return "agreement-only-kill"
	}
	return "killed"
}

// survivorClass says why the mutant survived when no observation or work
// changed. infected reports whether it changed a value in a unit.
func (m mutation) survivorClass(infected bool) string {
	comparison := m.Operator == "binary-swap" && slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, m.Original)
	switch {
	case m.authored():
		return "not-observed"
	case m.Evidence == "dead code":
		return "dead-code"
	case m.Outside != "":
		return "outside-annotation"
	case unmeasured[m.Operator] || m.Operator == "binary-swap" && !comparison:
		return "not-distinguished"
	case (m.Operator == "if-true" || m.Operator == "if-false") && !infected:
		return "branch-never-taken"
	case comparison && !infected:
		return "not-infected"
	}
	return "not-observed"
}

// The operators whose infection no site measures, since each changes a value
// only on some inputs: upstream's loop-false, value-undefined, field-drop,
// delete-call and return-undefined, and a logical binary-swap. Every other
// operator records where it infects: an if where the condition took the
// other outcome, a comparison where its operators disagree, and the rest
// wherever they change the value.
var unmeasured = map[string]bool{"loop-false": true, "value-zero": true, "field-drop": true, "delete-call": true, "return-zero": true}
