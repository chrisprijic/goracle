package main

import (
	"cmp"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"
	"time"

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
	// Outside are the failures of a mutant's run outside every unit that the
	// baseline did not have.
	Outside []verdict
	// Printed holds the first line each test printed, when the process
	// failed.
	Printed map[string]string
	// Startup holds the sites reached outside every unit.
	Startup map[string]bool
	// Untracked means the run read an input outside the fingerprint, or left
	// no action log to show what it read.
	Untracked bool
	// Asked holds the environment variables that the run read by name.
	Asked []string
	// Times holds how long each test took, as the test binary prints it.
	Times map[string]time.Duration
	// Spent is how long the run's tests took, from the first one's start to
	// the run's end.
	Spent time.Duration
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
		row.Outcome = outcomeDoesNotApply
		return
	}
	passing := map[string]bool{}
	for name, rec := range b.rows {
		if !b.excluded[name].failing() {
			passing[rec.File] = true
		}
	}
	judges, compared := false, false
	for _, name := range names(b.rows) {
		rec := b.rows[name]
		if !g.Owns(rec.Owns, m.File, m.Function) {
			continue
		}
		row.Owners = append(row.Owners, name)
		row.listed = row.listed || g.Lists(rec.Owns, m.File, m.Function)
		why := b.excluded[name]
		judges = judges || why == ""
		reaches := rec.Kind != "broken" && (m.authored() || rec.Hits[m.ID])
		if reaches {
			reached = append(reached, name)
		}
		switch {
		case why.failing():
			if reaches || !passing[rec.File] {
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
		row.Outcome = outcomeUncovered
	case judges && len(reached) > 0:
		return row, reached
	case len(reached) > 0:
		// Only owners left out reached it.
		row.Outcome, row.Class = outcomeSurvived, classIndeterminate
	default:
		row.Outcome = outcomeUnreached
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
	case row.Outcome == outcomeKilled || len(row.Owners) == 0:
		row.BlockedBy = nil
	case !row.listed:
		row.Detected, row.Outcome = row.category(), outcomeUncovered
		row.FailedBy, row.BlockedBy = row.BlockedBy, nil
	case len(row.BlockedBy) > 0:
		return result{mutation: row.mutation, Outcome: outcomeBlocked, Owners: row.Owners, BlockedBy: row.BlockedBy}
	}
	return row
}

// ordinary reports whether --ordinary runs the ordinary tests against the
// settled row: a survivor, the only outcome with a class, or an unreached
// mutant, listed or uncovered.
func (row result) ordinary() bool {
	return row.Class != "" || row.Outcome == outcomeUnreached || row.Detected == outcomeUnreached
}

func above(after, before, ratio uint64) bool {
	afterHi, afterLo := bits.Mul64(after, 100)
	beforeHi, beforeLo := bits.Mul64(before, ratio)
	return afterHi > beforeHi || afterHi == beforeHi && afterLo > beforeLo
}

// verdict is one failure of a mutant's run.
type verdict struct{ test, law, detail string }

// verdicts are the failures of a mutant's run, by the outcome each shows.
type verdicts map[outcome][]verdict

// ranked are the outcomes a failure can show, the one that decides first.
var ranked = []outcome{outcomeKilled, outcomeTimeout, outcomeAgreementOnlyKill, outcomeRandomOnlyKill, outcomeUnregisteredKill, outcomeCrashed, outcomeFrameworkError}

// classify decides what happened to a mutant in its run: the first ranked
// failure, or else evidence the run left out, or else that it survived, with
// the class that says why.
func (b baseline) classify(row result, reached []string, run execution) result {
	owners, failures := row.Owners, verdicts{}
	// Neither the records of the unit that passed the budget nor any later
	// unit's count.
	over, spent := b.overBudget(reached, run)
	if spent {
		failures.add(b.rows[over.Test], over)
		owners, reached = run.startedBefore(over.Seq, owners), run.startedBefore(over.Seq, reached)
	}
	// A failing owner that ended short blocks the mutant by itself, unless a
	// kill decides, whoever else reached the site.
	if blockers := b.collectFailures(failures, row.mutation, owners, reached, run); len(blockers) > 0 {
		row.BlockedBy = blockers
	}
	if len(run.Outside) > 0 {
		failures[outcomeCrashed] = append(failures[outcomeCrashed], run.Outside...)
	}
	row, extra, missing := b.compare(row, reached, run)
	// The per-test limit is the backstop to the report, and the mutant limit
	// is out of time.
	if run.Status == "timeout" && !spent {
		failures[outcomeTimeout] = append(failures[outcomeTimeout], verdict{test: run.Running, detail: run.Cause})
	}
	switch {
	case len(failures) > 0:
		return failures.decide(row)
	case len(missing) > 0:
		row.Outcome, row.Detail = outcomeSetupError, "missing evidence from "+strings.Join(missing, ", ")
		return row
	case run.Status != "":
		row.Outcome, row.Detail = outcomeCrashed, run.Log
		return row
	}
	row.Outcome = outcomeSurvived
	switch {
	case len(row.Changed) > 0:
		row.Class, row.Test = classNotJudged, row.Changed[0]
	case !slices.ContainsFunc(reached, func(name string) bool { return b.excluded[name] == "" }):
		// Only owners left out reached it.
		row.Class = classIndeterminate
	case extra != nil:
		row.Class, row.Work = classExtraWork, extra
	default:
		row.Class = row.survivorClass(row.InfectedBy != "")
		if row.Class == classBranchNeverTaken {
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
	units := slices.SortedFunc(maps.Values(run.Records), func(recA, recB evidence.Record) int { return cmp.Compare(recA.Seq, recB.Seq) })
	for _, rec := range units {
		if _, counted := b.work[rec.Test]; !counted || !files[rec.File] || rec.Key != b.rows[rec.Test].Key || rec.Clocked || rec.Kind == "timeout" {
			continue
		}
		if spent += rec.Work; spent > budget {
			rec.Kind, rec.Law, rec.Detail = "violation", "bounded work", fmt.Sprintf("the mutant's units did %d operations, past its budget of %d", spent, budget)
			return rec, true
		}
	}
	return over, false
}

// startedBefore returns the names whose unit started before the one numbered
// seq, or left no record.
func (run execution) startedBefore(seq uint64, names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		rec, ok := run.Records[name]
		return ok && rec.Seq >= seq
	})
}

// collectFailures adds what failed in the owners' units to failures. Every
// owner that judges, reached or not, judges the run, since it can read what
// a reaching one saved, as every test of upstream's owner files does. The
// blockers are the owners failing with no mutant active that a cut or a
// deadlock ended.
func (b baseline) collectFailures(failures verdicts, m mutation, owners, reached []string, run execution) (blockers []string) {
	for _, name := range owners {
		// A unit of another file or label can take the baseline unit's test
		// name in the mutant's run. It is another unit.
		base := b.rows[name]
		rec, ok := run.Records[name]
		ok = ok && rec.Key == base.Key
		// A unit left out judges nothing, and its work counts nowhere. It
		// can still end short: its timeout is a gap, as any unit's is, and so
		// is its cut or deadlock.
		if why := b.excluded[name]; why != "" {
			switch {
			case !ok:
			case rec.Kind == "timeout":
				failures.add(rec, rec)
			case endedShort(rec):
				failures.addInconclusive(rec)
				if why.failing() {
					blockers = append(blockers, name)
				}
			}
			continue
		}
		for _, v := range run.earlyVerdicts(base, rec) {
			failures.add(base, v)
		}
		if !ok {
			continue
		}
		if extra := b.extraWork(m, rec); extra != nil && base.Ratio > 0 && above(extra.After, extra.Before, base.Ratio) && slices.Contains(reached, name) {
			rec.Kind, rec.Law, rec.Detail = "violation", "work bound", fmt.Sprintf("%d operations became %d", extra.Before, extra.After)
		}
		// A cut decides only by a count that no clock could move: the unit's
		// baseline runs agreed with no clock and the mutant's run read none.
		_, counted := b.work[name]
		switch {
		case rec.Cut && (!counted || rec.Clocked):
			failures.addInconclusive(rec)
		case rec.Kind != "":
			failures.add(base, rec)
		}
	}
	return blockers
}

// endedShort reports whether a cut or a deadlock ended the unit.
func endedShort(rec evidence.Record) bool {
	return rec.Cut || rec.Kind == "violation" && rec.Law == "no progress"
}

// earlyVerdicts returns the verdicts that base's unit wrote as it accepted
// them and that rec, its final record, does not repeat. They count even when
// a cut, a hang or the end of its process came after them, as upstream's
// early rows do (oracle-gaps/check.mjs lines 170 to 190). The unit's final
// violation of the same law stands for one on the same route, in its own
// place after the others, and lends it the counterexample on another.
func (run execution) earlyVerdicts(base, rec evidence.Record) (early []evidence.Record) {
	for _, v := range run.Verdicts[base.Test] {
		if v.Key != base.Key {
			continue
		}
		if !rec.Cut && rec.Key == v.Key && rec.Kind == v.Kind && rec.Law == v.Law {
			if rec.Route == v.Route {
				continue
			}
			v.Detail = rec.Detail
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
		rec, ok := run.Records[name]
		if !ok || rec.Key != base.Key {
			missing = append(missing, name)
			continue
		}
		if extra == nil {
			extra = b.extraWork(row.mutation, rec)
		}
		if rec.Digest != base.Digest {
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

// extraWork is how much more work the passing unit of rec did than its
// baseline, or nil when it did no more, or when the count cannot be compared:
// a clock or an authored edit could explain it, or its route gives no
// verdict.
func (b baseline) extraWork(m mutation, rec evidence.Record) *work {
	before, counted := b.work[rec.Test]
	if m.authored() || !counted || rec.Kind != "" || rec.Clocked || rec.Work <= before || !slices.Contains(production, rec.Route) {
		return nil
	}
	bound := uint64(100)
	if before > 0 {
		bound = (100*rec.Work - 1) / before
	}
	return &work{rec.Test, before, rec.Work, fmt.Sprintf("%d.%02d", bound/100, bound%100)}
}

// add records the failure rec under its outcome, given base, the unit's
// baseline record.
func (failures verdicts) add(base, rec evidence.Record) {
	shown := outcomeOf(base, rec)
	if shown == outcomeFrameworkError {
		rec.Law = ""
	}
	detail, _, _ := strings.Cut(rec.Detail, "\nreplay:")
	failures[shown] = append(failures[shown], verdict{rec.Test, rec.Law, detail})
}

// addInconclusive records a cut or a deadlock that decides nothing, since a
// clock could explain it or its unit is left out of judging. It ranks as a
// timeout, and the mutant is indeterminate unless a kill decides.
func (failures verdicts) addInconclusive(rec evidence.Record) {
	cause := "spin"
	if !rec.Cut {
		cause = "no progress"
	}
	failures[outcomeTimeout] = append(failures[outcomeTimeout], verdict{rec.Test, rec.Law, cause})
}

// decide gives the row the first ranked outcome in failures, which is not
// empty, with the tests and laws behind it.
func (failures verdicts) decide(row result) result {
	i := slices.IndexFunc(ranked, func(o outcome) bool { return len(failures[o]) > 0 })
	row.Outcome = ranked[i]
	first := failures[row.Outcome][0]
	row.Test, row.Law, row.Detail = first.test, first.law, first.detail
	for _, v := range failures[row.Outcome] {
		if v.test != "" && !slices.Contains(row.By, v.test) {
			row.By = append(row.By, v.test)
		}
		if v.law != "" && !slices.Contains(row.Laws, v.law) {
			row.Laws = append(row.Laws, v.law)
		}
	}
	switch {
	case row.Outcome == outcomeKilled:
		row.RandomAlso = len(failures[outcomeRandomOnlyKill]) > 0
	case row.Outcome == outcomeTimeout && first.law != "":
		row.Outcome, row.Class = outcomeSurvived, classIndeterminate
	}
	return row
}

// outcomeOf is the outcome that the failure rec shows. A property's units
// keep their routes, so a record of another route than base, the unit's
// baseline record, is another unit that took its name. A custom unit
// registers routes as it runs.
func outcomeOf(base, rec evidence.Record) outcome {
	switch {
	case base.Comparison != "custom" && rec.Route != base.Route:
		return outcomeUnregisteredKill
	case rec.Kind == "timeout":
		return outcomeTimeout
	case rec.Route == route.Calibration:
		return outcomeFrameworkError
	case rec.Kind != "violation":
		return outcomeCrashed
	case rec.Route == route.RandomSeed:
		return outcomeRandomOnlyKill
	case !slices.Contains(production, rec.Route):
		return outcomeUnregisteredKill
	case rec.Law == "reach agreement":
		return outcomeAgreementOnlyKill
	}
	return outcomeKilled
}

// survivorClass says why the mutant survived when no observation or work
// changed. infected reports whether it changed a value in a unit.
func (m mutation) survivorClass(infected bool) outcome {
	switch {
	case m.authored():
		return classNotObserved
	case m.Evidence == "dead code":
		return classDeadCode
	case m.Outside != "":
		return classOutsideAnnotation
	case !m.measured():
		return classNotDistinguished
	case m.forced() && !infected:
		return classBranchNeverTaken
	case m.comparison() && !infected:
		return classNotInfected
	}
	return classNotObserved
}

// measured reports whether the operator mutant's site records each place
// where it changes a value.
func (m mutation) measured() bool {
	return !unmeasured[m.Operator] && (m.Operator != "binary-swap" || m.comparison())
}

// comparison reports whether the mutant swaps a comparison operator.
func (m mutation) comparison() bool {
	return m.Operator == "binary-swap" && slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, m.Original)
}

// forced reports whether the mutant forces the outcome of a condition.
func (m mutation) forced() bool { return m.Operator == "if-true" || m.Operator == "if-false" }

// The operators whose infection no site measures, since each changes a value
// only on some inputs: upstream's loop-false, value-undefined, field-drop,
// delete-call and return-undefined, and a logical binary-swap. Every other
// operator records where it infects: an if where the condition took the
// other outcome, a comparison where its operators disagree, and the rest
// wherever they change the value.
var unmeasured = map[string]bool{"loop-false": true, "value-zero": true, "field-drop": true, "delete-call": true, "return-zero": true}
