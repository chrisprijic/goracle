package main

import (
	"fmt"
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
	Failed      []string
	// Untracked means the run read an input outside the fingerprint, or left
	// no action log to show what it read.
	Untracked bool
}

type baseline struct {
	findings []evidence.Record
	rows     records
	excluded map[string]string
	work     map[string]uint64
	// schedule selects the tests the instrumented passes ran. A mutant's
	// run runs them all, so a test that reaches no mutant still sets the
	// state a later test reads, as it did in the baseline.
	schedule  string
	untracked bool
	seconds   [2]float64 // each instrumented pass's time
}

// compareRuns sets aside each test that failed in the first instrumented
// pass or ran differently in the second, and keeps the work of each that
// ran alike with no clock on a production route.
func compareRuns(first, second execution) baseline {
	b := baseline{rows: first.Records, excluded: map[string]string{}, work: map[string]uint64{}}
	for name, a := range first.Records {
		z, ok := second.Records[name]
		switch {
		case a.Kind != "":
			b.excluded[name] = "failing " + a.Kind
		case !ok || z.Key != a.Key || z.Kind != "" || a.Digest != z.Digest || a.Route != z.Route || !slices.Equal(a.Owns, z.Owns):
			b.excluded[name] = "nondeterministic"
		case a.Work == z.Work && !a.Clocked && !z.Clocked && slices.Contains(production, a.Route):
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

// production are the routes whose units count work.
var production = []route.Route{route.Case, route.FixedHistory, route.FixedSeed, route.RandomSeed}

type ownershipGraph interface {
	Owns([]string, string, string) bool
}

func (b baseline) targets(g ownershipGraph, m mutation) (row result, eligible []string) {
	row.mutation = m
	if m.authored() && m.patch == nil {
		row.Outcome = "does-not-apply"
		return
	}
	unstable := false
	for _, name := range names(b.rows) {
		r := b.rows[name]
		if !g.Owns(r.Owns, m.File, m.Function) {
			continue
		}
		row.Owners = append(row.Owners, name)
		if !m.authored() && !r.Hits[m.ID] && r.Kind != "broken" {
			continue
		}
		if why := b.excluded[name]; why != "" {
			if why == "nondeterministic" {
				unstable = true
			} else {
				row.BlockedBy = append(row.BlockedBy, name)
			}
			continue
		}
		eligible = append(eligible, name)
	}
	switch {
	case len(row.Owners) == 0:
		row.Outcome = "unowned"
	case len(eligible) > 0:
		row.BlockedBy = nil
	case len(row.BlockedBy) > 0:
		row.Outcome = "blocked"
	case unstable:
		row.Outcome, row.Class = "survived", "indeterminate"
	default:
		row.Outcome = "unreached"
	}
	return
}

func above(after, before, ratio uint64) bool {
	a, b := bits.Mul64(after, 100)
	x, y := bits.Mul64(before, ratio)
	return a > x || a == x && b > y
}

func (b baseline) classify(row result, eligible []string, run execution) result {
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
			case a.Law == "bounded work" && a.Clocked:
				outcome = "indeterminate"
			default:
				outcome = "killed"
			}
		}
		msg, _, _ := strings.Cut(a.Detail, "\nreplay:")
		groups[outcome] = append(groups[outcome], verdict{name, a.Law, msg})
	}
	for _, name := range eligible {
		// A unit of another file or label can take the baseline unit's test
		// name in the mutant's run. It is another unit.
		base := b.rows[name]
		a, ok := run.Records[name]
		// A verdict that a unit wrote as it accepted it counts even when a
		// cut, a hang or the end of its process came after it, as
		// upstream's early rows do (oracle-gaps/check.mjs lines 170 to 190).
		// The unit's final violation of the same law stands for it on the
		// same route, and lends it the counterexample on another. The unit
		// accepted that law, so no clock explains the record, even when the
		// law is named bounded work.
		for _, v := range run.Verdicts[name] {
			if v.Key != base.Key {
				continue
			}
			if a.Key == v.Key && a.Kind == v.Kind && a.Law == v.Law {
				if a.Route == v.Route {
					a.Clocked = false
					continue
				}
				v.Detail = a.Detail
			}
			fail(name, base, v)
		}
		if !ok || a.Key != base.Key {
			missing = append(missing, name)
			continue
		}
		if !row.authored() && a.Kind == "" && !a.Clocked {
			if before, ok := b.work[name]; ok && a.Work > before {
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
		}
		if a.Kind != "" {
			fail(name, base, a)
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
	// Both wall limits are the backstop to the report, as upstream's per-test
	// limit is (classify.mjs:61-86).
	if run.Status == "timeout" {
		groups["timeout"] = append(groups["timeout"], verdict{detail: "backstop"})
	}
	for _, kind := range []string{"killed", "timeout", "agreement-only-kill", "random-only-kill", "unregistered-kill", "indeterminate", "crashed", "framework-error"} {
		vs := groups[kind]
		if len(vs) == 0 {
			continue
		}
		row.Outcome = kind
		if kind == "indeterminate" {
			row.Outcome, row.Class = "survived", kind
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
	if run.Status != "" {
		row.Outcome, row.Detail = "crashed", run.Log
		return row
	}
	row.Outcome = "survived"
	comparison := row.Operator == "binary-swap" && slices.Contains([]string{"==", "!=", "<", "<=", ">", ">="}, row.Original)
	switch {
	case len(row.Changed) > 0:
		row.Class, row.Test = "not-judged", row.Changed[0]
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
// delete-call and return-undefined, and a logical binary-swap
// (classify.mjs:393-417). Every other operator records where it infects:
// an if where the condition took the other outcome, a comparison where its
// operators disagree, and the rest wherever they change the value.
var unmeasured = map[string]bool{"loop-false": true, "value-zero": true, "field-drop": true, "delete-call": true, "return-zero": true}
