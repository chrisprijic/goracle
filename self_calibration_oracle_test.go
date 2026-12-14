// This oracle owns calibration units and reach counts: whether a calibration
// passes, which declarations of one fail the load, and how many histories
// each unit reports entering each state. It owns calibration.go#Property.calibrate,
// calibration.go#Property.reject, campaign.go#Property.calibrationCase,
// campaign.go#campaign.inspect and units.go#Property.units.
//
//	{Case: "f", Law: "three", Corrupt: item 0 → 3}            // → passes when f's clean run passes
//	{Case: "f", Law: "four", Corrupt: item 0 → 3}             // → fails: the fault broke law three
//	{Case: "f", Law: "three", Difference: "item 9"}           // → fails: the difference says "item 0 is 3"
//	{Case: "f", Pattern: "x*"}                                // → fails to load: the pattern matches empty text
//	Cases: {[0], [0 1]}, States: {saw-0}                      // → reach unit counts saw-0 twice
//
// Why does a calibration bound to a history that fails clean not pass even
// when its fault breaks the named law? The clean run must pass first: a
// wrong answer only shows the law's power on a history the law accepts.
//
// The mechanism: the selection, a named case or construction, or a search of
// cases, constructions and generated draws; the clean run; the wrong answer,
// a corrupted trace or a faulty driver judged under the named law; the
// counts, one per judged history entering a declared state.
//
// Law calibration (upstream calibration): a bound calibration runs only its
// history, passes exactly when the clean run passes and enters its declared
// states and the wrong answer violates the named law with the required
// difference text or pattern; an unbound one tries candidates in order and
// fails at the first clean failure; a calibration that names an unknown
// history, sets a pattern with a difference, or a pattern matching empty text
// fails the load. Law reach (upstream reach): every campaign or case unit
// reports, for each declared state, how many of its judged histories entered
// it, passing or violating, and none that failed before a verdict; an
// enumerated source's reach unit sums its cases, fails when a required state
// has none, and reports the same when run alone.
//
// The model learns from the log which histories a calibration or campaign
// tried and predicts each with judged.
//
// Limits: a run alone reach unit fails on a history's reach error, which the
// full run leaves to that history's own unit: goracle behavior, flagged as
// ambiguous upstream. Faults are drawn as item 0 or the last item set to 3 or 4.
package goracle_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type calObs struct {
	Unit, Kind string
	Ran        [][]int
}

func driveCalibration(s synthSpec, r *goracle.Recorder[calObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	if top := run.test("TestSelfRegistration"); top != nil && len(top.Output) > 0 {
		r.Observe("load", calObs{Kind: classify(top.Output)})
		return nil
	}
	for _, t := range run.units(s.ID) {
		if t.Record != nil && strings.HasPrefix(t.Record.Unit, "calibration: ") && !strings.HasPrefix(t.Record.Unit, "calibration: determinism") {
			r.Observe(t.Record.Unit, calObs{t.Record.Unit, t.Record.Kind, t.Ran})
		}
	}
	return nil
}

// rejects predicts whether the wrong answer of c on a clean history h
// violates c's law with the required difference.
func rejects(c synthCal, h []int) bool {
	k, v, law := 0, 3, "three"
	if c.Fault == "last" {
		k = len(h) - 1
	}
	if c.Four {
		v, law = 4, "four"
	}
	diff := fmt.Sprintf("item %d is %d", k, v)
	return c.Law == law && strings.Contains(diff, c.Difference) && (c.Pattern == "" || regexp.MustCompile(c.Pattern).MatchString(diff))
}

func calLoad(s synthSpec) string {
	names := map[string]bool{}
	for _, c := range s.Cases {
		names[c.Name] = true
	}
	for _, b := range s.Constructed {
		names[b.Name] = true
	}
	for _, c := range s.Calibrations {
		if c.Case != "" && !names[c.Case] || c.Pattern != "" && (c.Difference != "" || regexp.MustCompile(c.Pattern).MatchString("")) {
			return "calibration"
		}
	}
	return ""
}

// expectCalibration walks each unit's log: candidate by candidate, a clean
// run, then a wrong answer when the clean one passed.
func expectCalibration(s synthSpec, tr goracle.Trace[calObs]) goracle.Trace[calObs] {
	if l := calLoad(s); l != "" {
		return goracle.Trace[calObs]{{Checkpoint: "load", Value: calObs{Kind: l}}}
	}
	var want goracle.Trace[calObs]
	for i, o := range tr {
		c := s.Calibrations[min(i, len(s.Calibrations)-1)]
		w := calObs{Unit: "calibration: " + c.Name, Kind: "calibration"}
		enters := func(j int) []string {
			if c.Case != "" {
				j = -1
				for k, x := range s.Cases {
					if x.Name == c.Case {
						j = k
					}
				}
				for k, b := range s.Constructed {
					if b.Name == c.Case {
						j = len(s.Cases) + k
					}
				}
			}
			switch {
			case j >= 0 && j < len(s.Cases):
				return s.Cases[j].Enters
			case j >= 0 && j < len(s.Cases)+len(s.Constructed):
				return s.Constructed[j-len(s.Cases)].Enters
			}
			return nil
		}
		for j, at := 0, 0; at < len(o.Value.Ran); j++ {
			h := o.Value.Ran[at]
			w.Ran = append(w.Ran, h)
			if judged(s, h, enters(j)).Kind != "" {
				break
			}
			w.Ran, at = append(w.Ran, h), at+2
			if rejects(c, h) {
				w.Kind = ""
				break
			}
		}
		want = append(want, goracle.Observation[calObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

func calSpec(cals ...synthCal) synthSpec {
	return synthSpec{ID: "k", Generated: true, Runs: 1, Seeds: []uint64{1}, Alphabet: []int{0, 1, 2}, Measured: []string{"saw-1"}, Reaches: []int{1},
		Cases:        []synthCase{{Name: "f", Items: []int{0, 1}}, {Name: "bad", Items: []int{4}}, {Name: "missed", Items: []int{0}, Enters: []string{"saw-1"}}},
		Constructed:  []synthBuild{{Name: "c", Prefix: []int{1}, Enters: []string{"saw-1"}}},
		Calibrations: cals}
}

var calibration = goracle.Property[synthSpec, calObs]{
	ID: "self.calibration",
	Law: goracle.Law{Name: "calibration",
		Statement: "A bound calibration passes exactly when its history's clean run passes and enters its states and the wrong answer violates the named law with the required difference; an unbound one tries candidates in order and fails at the first clean failure; an unknown history, a pattern with a difference, or a pattern matching empty text fails the load.",
		Authority: "docs/reference.md Histories and reach (calibrations); ORC-006; upstream law calibration",
		Limits:    "Faults set item 0 or the last item to 3 or 4; the difference text is the synthetic check's."},
	Owns: []string{"calibration.go#Property.calibrate", "calibration.go#Property.reject", "campaign.go#Property.calibrationCase"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "bound outcomes", History: calSpec(
			synthCal{Name: "ok", Case: "f", Law: "three", Fault: "first"},
			synthCal{Name: "wrong law", Case: "f", Law: "four", Fault: "first"},
			synthCal{Name: "wrong difference", Case: "f", Law: "four", Fault: "last", Four: true, Difference: "item 0"},
			synthCal{Name: "pattern", Case: "c", Law: "four", Fault: "last", Four: true, Pattern: `^item \d is 4$`, Driver: true},
			synthCal{Name: "clean fails", Case: "bad", Law: "three", Fault: "first"},
			synthCal{Name: "missed state", Case: "missed", Law: "three", Fault: "first"},
		)},
		{Name: "unbound search", History: calSpec(synthCal{Name: "search", Law: "three", Fault: "first", Driver: true})},
		{Name: "pattern with difference", History: calSpec(synthCal{Name: "both", Case: "f", Law: "three", Fault: "first", Difference: "is", Pattern: "is"})},
		{Name: "pattern matching empty", History: calSpec(synthCal{Name: "empty", Case: "f", Law: "three", Fault: "first", Pattern: "x*"})},
		{Name: "unknown history", History: calSpec(synthCal{Name: "lost", Case: "nope", Law: "three", Fault: "first"})},
	},
	Generate: func(t *goracle.Tape) synthSpec {
		s := calSpec()
		s.Cases[0].Items = genItems(t, []int{0, 1, 2, 3})
		for i := range 1 + t.Intn(3) {
			s.Calibrations = append(s.Calibrations, synthCal{Name: fmt.Sprintf("k%d", i),
				Case: []string{"f", "bad", "missed", "c", "", "nope"}[t.Intn(6)], Law: []string{"three", "four"}[t.Intn(2)],
				Fault: []string{"first", "last"}[t.Intn(2)], Four: t.Bool(), Driver: t.Bool(),
				Difference: []string{"", "", "is 3", "item 0", "item 2"}[t.Intn(5)], Pattern: []string{"", "", "", `is \d$`, "q?"}[t.Intn(5)]})
		}
		return s
	},
	Runs: 20, Seeds: []uint64{1},
	ModelWithTrace: expectCalibration, Driver: driveCalibration,
	Check: func(_ synthSpec, got, want goracle.Trace[calObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "calibration"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, calObs]{{Name: "wrong law accepted", Case: "bound outcomes", Law: "calibration",
		Corrupt: func(tr goracle.Trace[calObs]) goracle.Trace[calObs] {
			tr[1].Value.Kind = ""
			return tr
		}}},
}

func TestSelfCalibration(t *testing.T) { t.Parallel(); calibration.Run(t) }

type reachObs struct {
	Unit, Kind string
	Reach      map[string]int
	Ran        [][]int
}

func driveReach(s synthSpec, r *goracle.Recorder[reachObs]) error {
	s.NoShrink = true
	for _, lane := range []string{"full", "alone"} {
		run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"},
			Run: map[string]string{"alone": "^TestSelfRegistration$/^" + s.ID + "$/^reach$"}[lane]})
		if err != nil {
			return err
		}
		for _, t := range run.units(s.ID) {
			if t.Record != nil && t.Record.Route != "calibration" || t.Record != nil && t.Record.Unit == "reach" {
				r.Observe(lane, reachObs{t.Record.Unit, t.Record.Kind, t.Record.Reach, t.Ran})
			}
		}
	}
	return nil
}

// addReach counts the states a judged history entered: one that passed or
// violated its law; a failure before a verdict counts nothing.
func addReach(counts map[string]int, s synthSpec, h []int, v outcome) {
	if v.Kind == "" || v.Kind == "violation" {
		for st := range reached(s, h) {
			counts[st]++
		}
	}
}

func zeroCounts(s synthSpec) map[string]int {
	counts := map[string]int{}
	for _, st := range append(append([]string{}, s.States...), s.Measured...) {
		counts[st] = 0
	}
	return counts
}

// entersOf is the states a unit's histories must enter.
func entersOf(s synthSpec, unit string) []string {
	for _, c := range s.Cases {
		if strings.HasSuffix(unit, ": "+caseName(c)) && !strings.HasPrefix(unit, "fixed seed") && !strings.HasPrefix(unit, "random seed") {
			return c.Enters
		}
	}
	for _, b := range s.Constructed {
		if strings.HasSuffix(unit, ": "+b.Name) {
			return b.Enters
		}
	}
	return nil
}

// expectReach: a campaign or case unit counts its judged histories up to its
// first failure; the reach unit sums the cases' own counts, or alone judges
// them itself and stops at a reach error; a required state with no entry
// fails it.
func expectReach(s synthSpec, tr goracle.Trace[reachObs]) goracle.Trace[reachObs] {
	var want goracle.Trace[reachObs]
	for _, o := range tr {
		w := reachObs{Unit: o.Value.Unit, Reach: zeroCounts(s)}
		if w.Unit == "reach" {
			for _, c := range s.Cases {
				v := judged(s, c.Items, c.Enters)
				if o.Checkpoint == "alone" {
					w.Ran = append(w.Ran, c.Items)
					if v.Kind == "reach" {
						w.Kind = "reach"
						break
					}
				}
				addReach(w.Reach, s, c.Items, v)
			}
			for _, st := range s.States {
				if w.Kind == "" && w.Reach[st] == 0 {
					w.Kind = "reach"
				}
			}
		} else {
			for _, h := range o.Value.Ran {
				w.Ran = append(w.Ran, h)
				v := judged(s, h, entersOf(s, w.Unit))
				addReach(w.Reach, s, h, v)
				if w.Kind = v.Kind; v.Kind != "" {
					break
				}
			}
		}
		want = append(want, goracle.Observation[reachObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

func genReach(t *goracle.Tape) synthSpec {
	s := genSpec(t, "r", [][]int{{0, 1, 2}, {0, 1, 3, 6}}[t.Intn(2)])
	s.Reaches = []int{0, 1, 2}[:t.Intn(4)]
	s.Measured = []string{"saw-0", "saw-1"}[:t.Intn(3)]
	if t.Bool() {
		s.States, s.Measured = s.Measured, nil
		for i := range s.Constructed {
			s.Constructed[i].Enters = s.States
		}
		if s.Generated && len(s.States) > 0 && len(s.Constructed) == 0 {
			s.Constructed = []synthBuild{{Name: "r", Prefix: []int{0}, Enters: s.States}}
		}
	}
	for i := range s.Cases {
		if t.Intn(3) == 0 && len(s.States) > 0 {
			s.Cases[i].Enters = s.States[:1]
		}
	}
	return s
}

var reachLaw = goracle.Property[synthSpec, reachObs]{
	ID: "self.reach",
	Law: goracle.Law{Name: "reach",
		Statement: "Every campaign or case unit reports, per declared state, how many of its judged histories entered it, passing or violating, none that failed before a verdict; the reach unit sums its cases without rerunning them, judges them itself when run alone, and fails when a required state has no entry.",
		Authority: "docs/reference.md Histories and reach; ORC-015; upstream law reach",
		Limits:    "The synthetic shrinker offers no reductions so the log contains only campaign histories. Probe-bound reach is judged by self.agreement. A reach unit run alone fails on a case's reach error, which the full run leaves to that case: flagged."},
	Owns: []string{"campaign.go#campaign.inspect", "units.go#Property.units", "run.go#Property.Run"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "enumerated counts", History: synthSpec{ID: "r", States: []string{"saw-0"}, Measured: []string{"saw-1"}, Reaches: []int{0, 1},
			Cases: []synthCase{{Name: "a", Items: []int{0}}, {Name: "b", Items: []int{0, 3}}, {Name: "c", Items: []int{1, 6}}, {Name: "d", Items: []int{1}}}}},
		{Name: "required state missed", History: synthSpec{ID: "r", States: []string{"saw-2"}, Reaches: []int{2}, Cases: []synthCase{{Name: "a", Items: []int{0}}}}},
		{Name: "alone stops at a reach error", History: synthSpec{ID: "r", Measured: []string{"saw-0"}, Reaches: []int{0, 1},
			Cases: []synthCase{{Name: "a", Items: []int{0}}, {Name: "b", Items: []int{1}}, {Name: "c", Items: []int{0}}}}},
		{Name: "campaign counts", History: synthSpec{ID: "r", Generated: true, Runs: 3, Seeds: []uint64{1}, Alphabet: []int{0, 1, 3}, Bases: 2,
			States: []string{"saw-1"}, Measured: []string{"saw-0"}, Reaches: []int{0, 1}, Constructed: []synthBuild{{Name: "c", Prefix: []int{1}, Enters: []string{"saw-1"}}}}},
	},
	Generate: genReach, Runs: 16, Seeds: []uint64{1},
	ModelWithTrace: expectReach, Driver: driveReach,
	Check: func(_ synthSpec, got, want goracle.Trace[reachObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "reach"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, reachObs]{{Name: "driver error counted", Case: "enumerated counts", Law: "reach",
		Corrupt: func(tr goracle.Trace[reachObs]) goracle.Trace[reachObs] {
			tr[2].Value.Reach["saw-1"] = 1
			return tr
		}}},
}

func TestSelfReach(t *testing.T) { t.Parallel(); reachLaw.Run(t) }
