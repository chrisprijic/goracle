// This oracle owns what a failing unit reports after shrinking, how long a
// unit may run, and which histories a property may hold. It owns
// campaign.go#campaign.reduce, fidelity.go#FailureReport.Record,
// campaign.go#campaign.generate and validate.go#Property.validate.
//
//	draws [1 3 4], Shrink drops and lowers items // → counterexample [3]: law "three" at "item 0" kept
//	draws [2 6], no Shrink                       // → driver error; the counterexample still fails as one
//	Timeout: 600ms, each shrink try 30ms          // → law "four" reported, no shrink after 300ms
//	Timeout: 200ms, eight 40ms histories          // → that unit times out; a one-history unit passes
//	Accepts rejects [5]; Cases: {[5]}             // → fails to load, naming the case
//
// Why does [1 3 4] shrink to [3] and not to [4]? Shrinking keeps the failure
// fingerprint: the law and checkpoint of the first failure. [4] fails law
// "four", a different failure, so the reducer rejects it.
//
// The mechanism: the original, the first failing history of the unit's own
// stream; the fingerprint, its law and checkpoint, or its kind; the budget,
// half the unit's Timeout, after which no shrink is accepted.
//
// Law shrink (upstream shrink): a failing unit reports the kind, law and
// checkpoint of its own first failure, its counterexample fails the same way,
// and with a Shrink function the counterexample is the greedy fixpoint of
// first accepted candidates. Law shrink budget: a unit whose first failure is
// judged early reports that failure, not a timeout, however long shrinking
// would take. Law timeout: Timeout limits each unit on its own; zero means the
// two-minute default and a negative one fails the load. Law membership: a case
// outside Accepts fails the load naming it; a construction built outside
// Accepts, a generated draw outside it, or a Build that panics fails its own
// unit as a generator error.
//
// The model reads the unit's log to learn the histories it ran and predicts
// the verdicts with judged. Timing witnesses keep wide margins: a passing
// unit sleeps at most two fifths of its limit, a timing-out one at least six
// fifths.
//
// Limits: byte shrinking without Shrink is not predicted, only its
// fingerprint. Upstream reads Timeout 0 or less as no timeout; goracle treats
// 0 as two minutes and refuses a negative one. A Build failure is a unit
// failure, not a load failure as upstream, since goracle builds lazily.
package goracle_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type shrinkObs struct {
	Unit                  string
	Kind, Law, Checkpoint string
	Original, Example     []int
	Ran                   [][]int
}

func fingerprint(s synthSpec, h []int) string {
	o := judged(s, h, nil)
	if o.Kind == "violation" {
		return o.Law + "@" + o.Checkpoint
	}
	return o.Kind
}

// greedy takes the first candidate that keeps the fingerprint, until none does.
func greedy(s synthSpec, h []int) []int {
	want, step := fingerprint(s, h), 0
	for changed := true; changed && step < 512; {
		changed = false
		for _, c := range shrinkCandidates(h) {
			if step++; step > 512 {
				break
			}
			if fingerprint(s, c) == want {
				h, changed = c, true
				break
			}
		}
	}
	return h
}

func originalOf(detail string) []int {
	for _, line := range strings.Split(detail, "\n") {
		if rest, ok := strings.CutPrefix(line, "original "); ok {
			rest, _, _ = strings.Cut(rest, ", reduced: ")
			var h []int
			if json.Unmarshal([]byte(rest[strings.LastIndex(rest, ": ")+2:]), &h) == nil {
				return h
			}
		}
	}
	return nil
}

func driveShrink(s synthSpec, r *goracle.Recorder[shrinkObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	for _, t := range run.units(s.ID) {
		if t.Record == nil || strings.HasPrefix(t.Record.Unit, "calibration: ") {
			continue
		}
		o := shrinkObs{Unit: t.Record.Unit, Kind: t.Record.Kind, Law: t.Record.Law, Checkpoint: t.Record.Checkpoint, Ran: t.Ran, Original: originalOf(t.Record.Detail)}
		_ = json.Unmarshal([]byte(t.Record.History), &o.Example)
		r.Observe(o.Unit, o)
	}
	return nil
}

// expectShrink: the original is the first failing history the unit ran; its
// verdict is reported; the counterexample is the greedy fixpoint, or for byte
// shrinking any history with the original's fingerprint.
func expectShrink(s synthSpec, tr goracle.Trace[shrinkObs]) goracle.Trace[shrinkObs] {
	var want goracle.Trace[shrinkObs]
	for _, o := range tr {
		w := shrinkObs{Unit: o.Value.Unit, Ran: o.Value.Ran}
		for _, h := range o.Value.Ran {
			v := judged(s, h, nil)
			if v.Kind == "" {
				continue
			}
			w.Kind, w.Law, w.Checkpoint, w.Original = v.Kind, v.Law, v.Checkpoint, h
			switch {
			case s.Shrink:
				w.Example = greedy(s, h)
			case strings.HasPrefix(w.Unit, "fixed history: "):
				w.Example = h
			case fingerprint(s, o.Value.Example) == fingerprint(s, h):
				w.Example = o.Value.Example
			}
			break
		}
		if strings.HasPrefix(w.Unit, "fixed history: ") {
			w.Original = nil
			if s.Shrink && w.Kind != "" {
				w.Original = w.Ran[0]
			}
		}
		want = append(want, goracle.Observation[shrinkObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

func shrinkSpec(alphabet []int, shrink bool, cases ...[]int) synthSpec {
	s := synthSpec{ID: "s", Generated: true, Runs: 4, Seeds: []uint64{1}, Alphabet: alphabet, Shrink: shrink, Bases: 1,
		Constructed: []synthBuild{{Name: "c", Prefix: []int{1}}}}
	for i, h := range cases {
		s.Cases = append(s.Cases, synthCase{Name: string(rune('a' + i)), Items: h})
	}
	return s
}

var shrinking = goracle.Property[synthSpec, shrinkObs]{
	ID: "self.shrink",
	Law: goracle.Law{Name: "shrink",
		Statement: "A failing unit reports the kind, law and checkpoint of its own first failure; its counterexample fails the same way; with Shrink it is the greedy fixpoint of first accepted candidates.",
		Authority: "docs/reference.md Replay and fuzzing (shrinking keeps the same failure fingerprint; Shrink gives smaller histories directly); upstream law shrink",
		Limits:    "Byte shrinking is judged by fingerprint only. Data and reach failures, whose messages vary, are not drawn."},
	Owns: []string{"campaign.go#campaign.reduce", "fidelity.go#FailureReport.Record", "campaign.go#campaign.generate"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "greedy keeps the law", History: shrinkSpec([]int{1, 3, 4}, true, []int{1, 3, 4}, []int{0, 6, 3})},
		{Name: "byte shrink keeps the stop", History: shrinkSpec([]int{0, 2, 6}, false, []int{2, 6})},
		{Name: "clocked spin", History: func() synthSpec { s := shrinkSpec([]int{1, 7}, true, []int{4, 7}); s.Clock = true; return s }()},
	},
	Generate: func(t *goracle.Tape) synthSpec {
		pool := []int{0, 1, 2, 3, 4, 6, 7}
		alphabet := []int{pool[t.Intn(7)], pool[t.Intn(7)], pool[t.Intn(7)]}
		s := shrinkSpec(alphabet, t.Bool(), genItems(t, pool))
		s.Clock, s.Strict = t.Bool(), t.Intn(4) == 0
		return s
	},
	Runs: 12, Seeds: []uint64{1},
	ModelWithTrace: expectShrink, Driver: driveShrink,
	Check: func(_ synthSpec, got, want goracle.Trace[shrinkObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "shrink"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, shrinkObs]{{Name: "shrunk to another law", Case: "greedy keeps the law", Law: "shrink",
		Corrupt: func(tr goracle.Trace[shrinkObs]) goracle.Trace[shrinkObs] {
			tr[0].Value.Example = []int{4}
			return tr
		}}},
}

func TestSelfShrink(t *testing.T) { t.Parallel(); shrinking.Run(t) }

// timingHistory is one spec whose units sleep; Slow counts the sleeping
// histories each unit runs, as the spec's author sized them.
type timingHistory struct {
	Spec synthSpec
	Slow map[string]int
	Load string
}

type timingObs struct{ Unit, Kind, Law string }

func driveTiming(h timingHistory, r *goracle.Recorder[timingObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}})
	if err != nil {
		return err
	}
	if top := run.test("TestSelfRegistration"); top != nil && len(top.Output) > 0 {
		r.Observe("load", timingObs{Kind: classifyTiming(top.Output)})
	}
	for _, t := range run.units(h.Spec.ID) {
		if t.Record != nil && h.Slow[t.Record.Unit] > 0 {
			r.Observe(t.Record.Unit, timingObs{t.Record.Unit, t.Record.Kind, t.Record.Law})
		}
	}
	return nil
}

func classifyTiming(lines []string) string {
	if text := strings.Join(lines, " "); strings.Contains(text, "negative timer or timeout") {
		return "negative timeout"
	} else {
		return text
	}
}

// expectTiming: a unit times out when its sleeping histories exceed the
// Timeout; a slow shrink still reports the first failure when the budget
// stops it at half the Timeout.
func expectTiming(h timingHistory) goracle.Trace[timingObs] {
	if h.Load != "" {
		return goracle.Trace[timingObs]{{Checkpoint: "load", Value: timingObs{Kind: h.Load}}}
	}
	limit := h.Spec.Timeout
	if limit == 0 {
		limit = 120000
	}
	var want goracle.Trace[timingObs]
	for _, u := range unitNames(h.Spec) {
		n := h.Slow[u]
		if n == 0 {
			continue
		}
		o := timingObs{Unit: u}
		if h.Spec.SlowShrink {
			o.Kind, o.Law = "violation", "four"
		} else if n*h.Spec.SlowMS > limit {
			o.Kind = "timeout"
		}
		want = append(want, goracle.Observation[timingObs]{Checkpoint: u, Value: o})
	}
	return want
}

func timingSpec(runs, timeout int) synthSpec {
	return synthSpec{ID: "t", Generated: true, Alphabet: []int{2}, Runs: runs, Seeds: []uint64{1}, Bases: 1, SlowOn: 2, SlowMS: 40, Timeout: timeout,
		Cases: []synthCase{{Name: "f", Items: []int{2}}}, Constructed: []synthBuild{{Name: "c", Prefix: []int{2}}}}
}

func slowUnits(runs int) map[string]int {
	return map[string]int{"fixed history: f": 1, "fixed seed 1: c": 1, "random seed: c": 1, "fixed seed 1: generated": runs, "random seed: generated": runs,
		"calibration: determinism: generated 0": 2, "calibration: determinism: fixed history: f": 2}
}

var slowShrink = func() synthSpec {
	s := synthSpec{ID: "b", Generated: true, Alphabet: []int{4}, Runs: 1, SlowOn: 4, SlowMS: 30, Timeout: 600, SlowShrink: true, Cases: []synthCase{{Name: "f", Items: []int{4}}}}
	return s
}()

var timing = goracle.Property[timingHistory, timingObs]{
	ID: "self.timeout",
	Law: goracle.Law{Name: "timeout",
		Statement: "Timeout limits each unit on its own, zero meaning the two-minute default and a negative one failing the load; a unit whose first failure is judged early reports it, not a timeout, because no shrink is accepted after half the Timeout.",
		Authority: "docs/reference.md Replay and fuzzing (shrinking stops accepting changes at half the unit's Timeout, default two minutes); upstream laws timeout and shrink budget",
		Limits:    "Wall-clock witnesses only, with fixed margins; no generated histories, so that load cannot move a verdict."},
	Owns: []string{"run.go#Property.Run", "campaign.go#campaign.generate", "campaign.go#campaign.reduce", "validate.go#Property.validateLaw"},
	Cases: []goracle.Case[timingHistory]{
		{Name: "each unit on its own", History: timingHistory{Spec: timingSpec(1, 200), Slow: slowUnits(1)}},
		{Name: "long stream times out", History: timingHistory{Spec: timingSpec(8, 200), Slow: slowUnits(8)}},
		{Name: "zero is the default", History: timingHistory{Spec: timingSpec(3, 0), Slow: slowUnits(3)}},
		{Name: "negative fails the load", History: timingHistory{Spec: timingSpec(1, -1), Load: "negative timeout"}},
		{Name: "shrink budget", History: timingHistory{Spec: slowShrink, Slow: map[string]int{"fixed history: f": 1, "random seed: generated": 1}}},
	},
	Model: expectTiming, Driver: driveTiming,
	Check: func(_ timingHistory, got, want goracle.Trace[timingObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "timeout"
		}
		return v
	},
	Calibrations: []goracle.Calibration[timingHistory, timingObs]{
		{Name: "one clock for the property", Case: "each unit on its own", Law: "timeout", Corrupt: func(tr goracle.Trace[timingObs]) goracle.Trace[timingObs] {
			tr[len(tr)-1].Value.Kind = "timeout"
			return tr
		}},
		{Name: "shrink ran out the clock", Case: "shrink budget", Law: "timeout", Corrupt: func(tr goracle.Trace[timingObs]) goracle.Trace[timingObs] {
			tr[0].Value = timingObs{Unit: tr[0].Value.Unit, Kind: "timeout"}
			return tr
		}},
	},
}

func TestSelfTimeout(t *testing.T) { t.Parallel(); timing.Run(t) }

type memberObs struct {
	Unit, Kind string
	Ran        [][]int
}

func driveMembership(s synthSpec, r *goracle.Recorder[memberObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	if top := run.test("TestSelfRegistration"); top != nil && len(top.Output) > 0 {
		name, _, _ := strings.Cut(strings.Join(top.Output, " "), ": history outside generator domain")
		r.Observe("load", memberObs{Kind: "outside " + name[strings.LastIndex(name, " ")+1:]})
	}
	for _, t := range run.units(s.ID) {
		if t.Record != nil {
			r.Observe(t.Record.Unit, memberObs{t.Record.Unit, t.Record.Kind, t.Ran})
		}
	}
	return nil
}

func accepted(h []int) bool { return len(h) >= 1 && len(h) <= 3 && !holds(h, 5) }

// expectMembership: a case outside Accepts fails the load, naming it; a
// construction whose prefix leaves the domain or panics fails its units; a
// generated unit that ran fewer histories than owed met a draw outside.
func expectMembership(s synthSpec, tr goracle.Trace[memberObs]) goracle.Trace[memberObs] {
	for _, c := range s.Cases {
		if !accepted(c.Items) {
			return goracle.Trace[memberObs]{{Checkpoint: "load", Value: memberObs{Kind: "outside " + c.Name}}}
		}
	}
	var want goracle.Trace[memberObs]
	for _, o := range tr {
		w := memberObs{Unit: o.Value.Unit, Ran: o.Value.Ran}
		owed := s.Runs
		for _, b := range s.Constructed {
			if strings.HasSuffix(w.Unit, ": "+b.Name) || strings.HasSuffix(w.Unit, "history: "+b.Name) {
				owed, _ = bases(s, b)
				if holds(b.Prefix, 5) || holds(b.Prefix, 9) {
					w.Kind = "generator"
				}
			}
		}
		if strings.HasPrefix(w.Unit, "calibration: determinism") {
			owed = 2
		}
		if w.Kind == "" && !strings.HasPrefix(w.Unit, "fixed history: ") && !strings.HasPrefix(w.Unit, "calibration: determinism: fixed") && len(w.Ran) < owed {
			w.Kind = "generator"
		}
		want = append(want, goracle.Observation[memberObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

var membership = goracle.Property[synthSpec, memberObs]{
	ID: "self.membership",
	Law: goracle.Law{Name: "membership",
		Statement: "A case outside Accepts fails the property's load, naming it; a construction built outside Accepts, a draw outside it, or a Build that panics fails its own unit as a generator error.",
		Authority: "docs/reference.md Replay and fuzzing (Accepts declares a domain); upstream law membership, mapped from fast-check take-back to Accepts",
		Limits:    "goracle builds constructions lazily, so a panicking Build fails its units, not the load. fast-check's unmapper has no Go counterpart."},
	Owns: []string{"validate.go#Property.validate", "campaign.go#Property.draw"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "case outside the domain", History: synthSpec{ID: "m", Generated: true, Runs: 1, Accepts: true, Alphabet: []int{0},
			Cases: []synthCase{{Name: "in", Items: []int{0}}, {Name: "out", Items: []int{0, 5}}, {Name: "long", Items: []int{0, 0, 0, 0}}}}},
		{Name: "construction outside and panicking", History: synthSpec{ID: "m", Generated: true, Runs: 2, Accepts: true, Alphabet: []int{0, 1}, Bases: 1,
			Constructed: []synthBuild{{Name: "out", Prefix: []int{5}}, {Name: "boom", Prefix: []int{9}}, {Name: "in", Prefix: []int{1}}}}},
		{Name: "draw outside", History: synthSpec{ID: "m", Generated: true, Runs: 4, Accepts: true, Alphabet: []int{5}}},
	},
	Generate: func(t *goracle.Tape) synthSpec {
		s := synthSpec{ID: "m", Generated: true, Runs: 1 + t.Intn(3), Accepts: true, Bases: 1, Alphabet: [][]int{{0, 1}, {0, 5}}[t.Intn(2)]}
		for i := range t.Intn(3) {
			s.Cases = append(s.Cases, synthCase{Name: string(rune('a' + i)), Items: genItems(t, []int{0, 1, 1, 5})})
		}
		for i := range t.Intn(3) {
			s.Constructed = append(s.Constructed, synthBuild{Name: string(rune('p' + i)), Prefix: []int{[]int{0, 5, 9}[t.Intn(3)]}})
		}
		return s
	},
	Runs: 12, Seeds: []uint64{1},
	ModelWithTrace: expectMembership, Driver: driveMembership,
	Check: func(_ synthSpec, got, want goracle.Trace[memberObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "membership"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, memberObs]{{Name: "outside accepted", Case: "construction outside and panicking", Law: "membership",
		Corrupt: func(tr goracle.Trace[memberObs]) goracle.Trace[memberObs] {
			tr[0].Value.Kind = ""
			return tr
		}}},
}

func TestSelfMembership(t *testing.T) { t.Parallel(); membership.Run(t) }
