package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

// The model of the classify oracle: pure functions of a clsHistory. See the
// law block in classify_oracle_test.go.

func clsDetail(name string) string { return "broke " + name + "\nreplay: token" }

// expectClassify is the decision table of docs/gaps.md, written as a rank
// over candidate verdicts. It reads only the history.
func expectClassify(h clsHistory) goracle.Trace[clsView] {
	base := clsView{Excluded: map[string]string{}}
	type row struct {
		u        unitRec
		name     string
		excluded string
	}
	var rows []row
	for i, u := range h.Units {
		r := row{u: u, name: clsNames[i]}
		// A failing first run is excluded by its kind. A second run that
		// differs in presence, status, digest, route or owners is
		// nondeterministic (docs/gaps.md: "A failing or unstable test cannot
		// decide a mutation").
		switch {
		case u.Kind != "":
			r.excluded = "failing " + u.Kind
		case u.Second != "" && u.Second != "work":
			r.excluded = "nondeterministic"
		case u.Second == "" && !u.Clocked && u.Route != evidence.Calibration:
			// "Work judgments require a repeatable route": equal counts on
			// two unclocked, non-calibration runs.
			base.Comparable = append(base.Comparable, r.name)
		}
		if r.excluded != "" {
			base.Excluded[r.name] = r.excluded
		}
		rows = append(rows, r)
	}
	if h.Extra {
		base.Excluded[clsExtra] = "nondeterministic"
	}
	want := clsView{}
	authored := h.Operator == "authored"
	finish := func(v clsView) goracle.Trace[clsView] {
		v.Status = v.Outcome
		switch {
		case v.Outcome == "unreached":
			v.Status = "uncovered"
		case v.Outcome == "survived" && v.Class == "indeterminate":
			v.Status = "indeterminate"
		case v.Outcome == "survived" && v.Class == "not-judged":
			v.Status = "survived"
		case v.Outcome == "survived":
			v.Status = "unobserved"
		}
		v.Gap = v.Outcome != "killed" && v.Outcome != "unowned"
		return goracle.Trace[clsView]{{Checkpoint: "baseline", Value: base}, {Checkpoint: "row", Value: v}}
	}
	if authored && !h.Applies {
		want.Outcome = "does-not-apply"
		return finish(want)
	}
	// Owners in name order. An operator mutant is judged only by owners that
	// reached it. A broken owner always counts, so it blocks.
	var eligible []row
	unstable := false
	for _, r := range rows {
		if !r.u.Owned {
			continue
		}
		want.Owners = append(want.Owners, r.name)
		if !authored && !r.u.Hit && r.u.Kind != "broken" {
			continue
		}
		switch r.excluded {
		case "":
			eligible = append(eligible, r)
		case "nondeterministic":
			unstable = true
		default:
			want.BlockedBy = append(want.BlockedBy, r.name)
		}
	}
	if h.Extra {
		want.Owners = append(want.Owners, clsExtra)
		unstable = true
	}
	switch {
	case len(want.Owners) == 0:
		want.Outcome = "unowned"
		return finish(want)
	case len(eligible) > 0:
		want.BlockedBy = nil
	case len(want.BlockedBy) > 0:
		want.Outcome = "blocked"
		return finish(want)
	case unstable:
		want.Outcome, want.Class = "survived", "indeterminate"
		return finish(want)
	default:
		want.Outcome = "unreached"
		return finish(want)
	}
	rank := []string{"killed", "timeout", "agreement-only-kill", "random-only-kill", "unregistered-kill", "indeterminate", "crashed", "framework-error", "setup-error"}
	type verdict struct{ test, law, detail string }
	found := map[string][]verdict{}
	var missing []string
	var rise *work
	for _, r := range eligible {
		u := r.u
		if !u.Present {
			missing = append(missing, r.name)
			continue
		}
		kind, law, detail := u.MKind, u.MLaw, clsDetail(r.name)
		comparable := slices.Contains(base.Comparable, r.name)
		// A rise in site evaluations on a comparable test suggests the
		// largest ratio, in hundredths, that would still reject it. A declared
		// ratio that the new count passes is a "work bound" verdict.
		if !authored && kind == "" && !u.MClocked && comparable && u.MWork > u.Work {
			if rise == nil {
				bound := uint64(100)
				if u.Work > 0 {
					bound = (100*u.MWork - 1) / u.Work
				}
				rise = &work{Test: r.name, Before: u.Work, After: u.MWork, Bound: hundredths(bound)}
			}
			if u.Ratio > 0 && 100*u.MWork > u.Work*u.Ratio {
				kind, law, detail = "violation", "work bound", itoa(u.Work)+" operations became "+itoa(u.MWork)
			}
		}
		if kind != "" {
			v := verdict{r.name, law, cutReplay(detail)}
			var outcome string
			// Only a behavioral law on the route the baseline registered,
			// replayable, and not the probe or clocked-work self-checks, kills.
			switch {
			case u.MRoute != u.Route:
				outcome = "unregistered-kill"
			case kind == "timeout":
				outcome = "timeout"
			case u.MRoute == evidence.Calibration:
				outcome, v.law = "framework-error", ""
			case kind != "violation" || law == "":
				outcome = "crashed"
			case u.MRoute == evidence.RandomSeed:
				outcome = "random-only-kill"
			case u.MRoute != evidence.Case && u.MRoute != evidence.FixedHistory && u.MRoute != evidence.FixedSeed:
				outcome = "unregistered-kill"
			case law == "reach agreement":
				outcome = "agreement-only-kill"
			case (law == "bounded work" || law == "no progress") && u.MClocked:
				outcome = "indeterminate"
			default:
				outcome = "killed"
			}
			found[outcome] = append(found[outcome], v)
		}
		if u.MDigest {
			want.Changed = append(want.Changed, r.name)
		}
		if u.Infected && want.InfectedBy == "" {
			want.InfectedBy = r.name
		}
		for _, pair := range u.Operands {
			if len(want.Operands) < 3 && !slices.Contains(want.Operands, pair) {
				want.Operands = append(want.Operands, pair)
			}
		}
	}
	if h.Status == "timeout" || h.Status == "setup-error" {
		found[h.Status] = append(found[h.Status], verdict{detail: "log"})
	}
	for _, kind := range rank {
		vs := found[kind]
		if len(vs) == 0 {
			continue
		}
		want.Outcome = kind
		if kind == "indeterminate" {
			want.Outcome, want.Class = "survived", kind
		}
		want.RandomAlso = kind == "killed" && len(found["random-only-kill"]) > 0
		want.Test, want.Law, want.Detail = vs[0].test, vs[0].law, vs[0].detail
		for _, v := range vs {
			if v.test != "" {
				want.By = append(want.By, v.test)
			}
			if v.law != "" && !slices.Contains(want.Laws, v.law) {
				want.Laws = append(want.Laws, v.law)
			}
		}
		return finish(want)
	}
	switch {
	case len(missing) > 0:
		want.Outcome, want.Detail = "setup-error", "missing evidence from "+join(missing)
		return finish(want)
	case h.Status != "":
		want.Outcome, want.Detail = "crashed", "log"
		return finish(want)
	}
	// A survivor gets the first class whose evidence it has, in the order of
	// the directives: a changed observation, an authored edit, more work, the
	// instrumenter's dead-code and type evidence, infection, a forced branch,
	// a comparison, and otherwise no distinguishing history.
	want.Outcome = "survived"
	switch {
	case len(want.Changed) > 0:
		want.Class, want.Test = "not-judged", want.Changed[0]
	case authored:
		want.Class = "not-observed"
	case rise != nil:
		want.Class, want.Work = "extra-work", rise
	case h.Evidence == "dead code":
		want.Class = "dead-code"
	case h.Outside != "":
		want.Class = "outside-annotation"
	case want.InfectedBy != "":
		want.Class = "not-observed"
	case h.Operator == "if-true":
		want.Class, want.Wanted = "branch-never-taken", "false"
	case h.Operator == "if-false":
		want.Class, want.Wanted = "branch-never-taken", "true"
	case h.From == "<" || h.From == "==":
		want.Class = "not-infected"
	default:
		want.Class = "not-distinguished"
	}
	return finish(want)
}

func hundredths(n uint64) string { return fmt.Sprintf("%d.%02d", n/100, n%100) }
func itoa(n uint64) string       { return strconv.FormatUint(n, 10) }
func join(xs []string) string    { return strings.Join(xs, ", ") }

// cutReplay keeps a verdict's message without its replay command.
func cutReplay(s string) string {
	msg, _, _ := strings.Cut(s, "\nreplay:")
	return msg
}
