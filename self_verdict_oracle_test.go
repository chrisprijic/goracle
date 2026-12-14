// This oracle owns the verdict a unit reports for one history, the
// determinism checks that repeat a history, and the agreement between a
// probe and its prediction. It owns property.go#Property.judge,
// clock.go#Clock.Advance, probe.go#Property.agreement,
// campaign.go#campaign.inspect and units.go#Property.determinism.
//
//	Cases: {[3, 6]}             // → law "three" at "item 0", the driver error kept as its cause
//	Cases: {[6, 3]}             // → driver error: the 3 is never recorded
//	MaxTimers: 5, Cases: {[4, 7]} // → law "four": recorded before the spin
//	MaxTimers: 5, Cases: {[1, 7]} // → law "bounded clock" at "clock"
//	Observe("item 0", func(){}) // → data error
//	Predict saw-0, probe never called // → law "reach agreement" at "states"
//
// Why does [3, 6] report law "three" while [6, 3] reports a driver error?
// The reference cuts the expected trace at a driver error and lets a
// violation at a recorded checkpoint take precedence. Only what was recorded
// can violate a law.
//
// The mechanism: the cut, where the driver stopped or the clock spun; the
// rank, data error, model panic, recorded violation, stop, agreement,
// undeclared state, missed state; the repeat, two runs of one history whose
// trace, states, probes and verdict must agree.
//
// Law verdict (upstream verdict, clock, data): for every enumerated history,
// its case unit reports the first failure in the rank above, with the law and
// checkpoint of a violation, and a stop after a recorded violation kept as the
// violation's cause. Law determinism: a determinism unit fails as unstable
// exactly when the two runs differ by data encoding (so -0 is not 0) or in
// their probes, and otherwise reports what a record-only run reports: a data
// or driver error, but no bounded clock. Law agreement: a probe-bound state
// disagrees with its prediction as law "reach agreement" at "states", after
// a driver error and a violation, saying "never reached" when the probe was
// never called; only an agreed entry counts as reach; each forced control
// passes when a candidate's clean run passes with the forced state's entry;
// and a probe on an ended history panics in the caller.
//
// The model is judged, independent of judge. The driver reads each unit's
// evidence record and the synthetic driver's log of the histories it ran.
//
// Limits: the cause of a violation is read from the record's detail line.
// After a spin the clock failure replaces a later driver error as the cause;
// upstream keeps the driver error. A late probe from a goroutine crashes the
// process, which only a lone history could witness.
package goracle_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type verdictObs struct {
	Unit                  string
	Kind, Law, Checkpoint string
	Cause                 string
}

// causeOf reads which stop a violation carries from the record's first line.
func causeOf(r *childRecord) string {
	first, _, _ := strings.Cut(r.Detail, "\n")
	switch {
	case r.Kind != "violation":
		return ""
	case strings.HasSuffix(first, errStop.Error()):
		return "driver"
	case r.Law != "bounded clock" && strings.Contains(first, `"bounded clock"`):
		return "clock"
	}
	return ""
}

func observeVerdicts(run childRun, id, prefix string, r *goracle.Recorder[verdictObs]) {
	for _, t := range run.units(id) {
		o := verdictObs{Unit: t.Name, Kind: "missing record"}
		if t.Record != nil {
			o = verdictObs{t.Record.Unit, t.Record.Kind, t.Record.Law, t.Record.Checkpoint, causeOf(t.Record)}
		}
		if strings.HasPrefix(o.Unit, prefix) {
			r.Observe(o.Unit, o)
		}
	}
}

// cause predicts which stop a decided violation carries.
func cause(s synthSpec, h []int, o outcome) string {
	six, cut := stops(s, h)
	switch {
	case o.Kind != "violation" || o.Law == "bounded clock" || o.Law == "reach agreement":
		return ""
	case cut < six:
		return "clock"
	case six < len(h):
		return "driver"
	}
	return ""
}

func expectVerdicts(s synthSpec) goracle.Trace[verdictObs] {
	var want goracle.Trace[verdictObs]
	for _, c := range s.Cases {
		o := judged(s, c.Items, c.Enters)
		name := "case: " + caseName(c)
		want = append(want, goracle.Observation[verdictObs]{Checkpoint: name, Value: verdictObs{name, o.Kind, o.Law, o.Checkpoint, cause(s, c.Items, o)}})
	}
	return want
}

func genVerdictSpec(t *goracle.Tape) synthSpec {
	s := synthSpec{ID: "v", Clock: t.Bool(), Strict: t.Intn(4) == 0, Bad: []string{"", "", "func", "chan"}[t.Intn(4)]}
	s.Reaches = []int{0, 1}[:t.Intn(3)]
	s.Measured = []string{"saw-0", "saw-1"}[:t.Intn(3)]
	for i := range 1 + t.Intn(4) {
		c := synthCase{Name: fmt.Sprintf("h%d", i), Items: genItems(t, []int{0, 1, 2, 3, 4, 6, 7})}
		if t.Intn(4) == 0 && len(s.Measured) > 0 {
			c.Enters = s.Measured[:1]
		}
		s.Cases = append(s.Cases, c)
	}
	return s
}

func verdictCase(name string, s synthSpec, items ...[]int) goracle.Case[synthSpec] {
	s.ID = "v"
	for i, h := range items {
		s.Cases = append(s.Cases, synthCase{Name: fmt.Sprintf("h%d", i), Items: h})
	}
	return goracle.Case[synthSpec]{Name: name, History: s}
}

var verdict = goracle.Property[synthSpec, verdictObs]{
	ID: "self.verdict",
	Law: goracle.Law{Name: "verdict",
		Statement: "Each case unit reports its history's first failure in the rank data error, model panic, recorded violation, stop (bounded clock for a spin, else driver error), reach agreement, undeclared state, missed state, with a later stop kept as a violation's cause.",
		Authority: "docs/reference.md What gets judged and Logical time; docs/data.md; upstream laws verdict, clock and data",
		Limits:    "Enumerated histories of one to three items; a model panic is drawn only for a cut trace."},
	Owns: []string{"property.go#Property.judge", "clock.go#Clock.Advance", "property.go#Recorder.Observe"},
	Cases: []goracle.Case[synthSpec]{
		verdictCase("recorded violation keeps the stop", synthSpec{}, []int{3, 6}, []int{6, 3}, []int{0, 4, 6}),
		verdictCase("clock spin ranks as a stop", synthSpec{Clock: true}, []int{4, 7}, []int{1, 7, 3}, []int{7, 6}, []int{3, 7, 6}),
		verdictCase("data before every verdict", synthSpec{Bad: "func"}, []int{1, 3}, []int{0, 6, 1}, []int{3, 1, 6}),
		verdictCase("model panics on a cut trace", synthSpec{Strict: true, Clock: true}, []int{3, 6}, []int{0, 7}, []int{2}),
		verdictCase("undeclared after violation", synthSpec{Reaches: []int{1}}, []int{1}, []int{1, 3}, []int{0}),
	},
	Generate: genVerdictSpec, Runs: 20, Seeds: []uint64{1},
	Model: expectVerdicts,
	Driver: func(s synthSpec, r *goracle.Recorder[verdictObs]) error {
		run, err := runChild(childSuite{Specs: []synthSpec{s}})
		if err == nil {
			observeVerdicts(run, s.ID, "case: ", r)
		}
		return err
	},
	Calibrations: []goracle.Calibration[synthSpec, verdictObs]{
		{Name: "driver error outranks a recorded violation", Case: "recorded violation keeps the stop", Law: "verdict", Corrupt: func(tr goracle.Trace[verdictObs]) goracle.Trace[verdictObs] {
			tr[0].Value = verdictObs{Unit: tr[0].Value.Unit, Kind: "driver"}
			return tr
		}},
		{Name: "spin outranks a recorded violation", Case: "clock spin ranks as a stop", Law: "verdict", Corrupt: func(tr goracle.Trace[verdictObs]) goracle.Trace[verdictObs] {
			tr[0].Value.Law, tr[0].Value.Checkpoint = "bounded clock", "clock"
			return tr
		}},
	},
}

func TestSelfVerdict(t *testing.T) { t.Parallel(); verdict.Run(t) }

type detObs struct {
	Unit string
	Ran  [][]int
	Kind string
}

func driveDeterminism(s synthSpec, r *goracle.Recorder[detObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	for _, t := range run.units(s.ID) {
		if t.Record != nil && strings.HasPrefix(t.Record.Unit, "calibration: determinism") {
			r.Observe(t.Record.Unit, detObs{t.Record.Unit, t.Ran, t.Record.Kind})
		}
	}
	return nil
}

// expectDeterminism learns from the log which histories each unit checked:
// every one runs twice in a row, and the first that fails decides the unit.
func expectDeterminism(s synthSpec, tr goracle.Trace[detObs]) goracle.Trace[detObs] {
	var want goracle.Trace[detObs]
	for _, o := range tr {
		w := detObs{Unit: o.Value.Unit}
		for i := 0; i < len(o.Value.Ran); i += 2 {
			h := o.Value.Ran[i]
			w.Ran = append(w.Ran, h, h)
			if w.Kind = repeated(s, h); w.Kind != "" {
				break
			}
		}
		want = append(want, goracle.Observation[detObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

// repeated predicts one determinism check of h: unstable when the two runs
// differ (a noise observation alternates -0 and 0; a flipping probe), else
// the record-only verdict, which ignores law bounded clock.
func repeated(s synthSpec, h []int) string {
	six, cut := stops(s, h)
	switch {
	case s.Noise && holds(h, 2), s.Probe == "flip":
		return "unstable"
	case s.Bad != "" && holds(h[:six], 1):
		return "data"
	case cut < six:
		return ""
	case six < len(h):
		return "driver"
	}
	return ""
}

var determinism = goracle.Property[synthSpec, detObs]{
	ID: "self.determinism",
	Law: goracle.Law{Name: "determinism",
		Statement: "A determinism unit fails as unstable exactly when two runs of a history differ by data encoding or in probes, and otherwise reports the record-only verdict of the histories it repeats: a data or driver error, never bounded clock.",
		Authority: "docs/reference.md (the determinism checks compare the recorded trace, probe outcomes and reached states); docs/data.md (-0 differs from 0); upstream law determinism",
		Limits:    "That a determinism unit fails on a driver error is goracle behavior the docs do not state; flagged as ambiguous."},
	Owns: []string{"units.go#Property.determinism", "campaign.go#campaign.inspect"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "negative zero noise", History: synthSpec{ID: "d", Noise: true, Cases: []synthCase{{Name: "a", Items: []int{0}}, {Name: "b", Items: []int{2}}}}},
		{Name: "generated flipping probe", History: synthSpec{ID: "d", Generated: true, Runs: 1, Probe: "flip", Measured: []string{"saw-0"}, Cases: []synthCase{{Name: "a", Items: []int{1}}}}},
		{Name: "spin is not unstable", History: synthSpec{ID: "d", Clock: true, Generated: true, Runs: 1, Alphabet: []int{7}, Cases: []synthCase{{Name: "a", Items: []int{6}}}}},
	},
	Generate: func(t *goracle.Tape) synthSpec {
		s := genSpec(t, "d", []int{0, 1, 2, 6, 7})
		s.Noise, s.Clock = t.Bool(), t.Bool()
		s.Bad = []string{"", "chan"}[t.Intn(2)]
		return s
	},
	Runs: 12, Seeds: []uint64{1},
	ModelWithTrace: expectDeterminism,
	Driver:         driveDeterminism,
	Check: func(_ synthSpec, got, want goracle.Trace[detObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "determinism"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, detObs]{{Name: "noise ignored", Case: "negative zero noise", Law: "determinism",
		Corrupt: func(tr goracle.Trace[detObs]) goracle.Trace[detObs] {
			tr[0].Value.Kind = ""
			return tr
		}}},
}

func TestSelfDeterminism(t *testing.T) { t.Parallel(); determinism.Run(t) }

type agreeObs struct {
	Unit, Kind, Law, Checkpoint, Diagnosis string
	Reach                                  int
	Ran                                    [][]int
}

func driveAgreement(s synthSpec, r *goracle.Recorder[agreeObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{s}, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	for _, t := range run.units(s.ID) {
		if t.Record == nil || !strings.HasPrefix(t.Record.Unit, "fixed history: ") && !strings.HasPrefix(t.Record.Unit, "calibration: probe ") {
			continue
		}
		o := agreeObs{Unit: t.Record.Unit, Kind: t.Record.Kind, Law: t.Record.Law, Checkpoint: t.Record.Checkpoint, Reach: t.Record.Reach["saw-0"], Ran: t.Ran}
		if strings.HasPrefix(o.Unit, "fixed history: ") && strings.Contains(t.Record.Detail, "(never reached)") {
			o.Diagnosis = "never reached"
		}
		r.Observe(o.Unit, o)
	}
	return nil
}

// expectAgreement predicts the fixed histories in order and each forced
// control from the candidates the log shows it tried. With a late probe,
// every judgment after the process's first fails as a driver error.
func expectAgreement(s synthSpec, tr goracle.Trace[agreeObs]) goracle.Trace[agreeObs] {
	var want goracle.Trace[agreeObs]
	first := true
	judge := func(h []int, enters []string) outcome {
		if s.Probe == "late" && !first {
			return outcome{Kind: "driver"}
		}
		first = false
		return judged(s, h, enters)
	}
	for _, o := range tr {
		w := agreeObs{Unit: o.Value.Unit, Ran: o.Value.Ran}
		if name, ok := strings.CutPrefix(w.Unit, "fixed history: "); ok {
			for _, c := range s.Cases {
				if c.Name == name {
					v := judge(c.Items, c.Enters)
					w.Kind, w.Law, w.Checkpoint = v.Kind, v.Law, v.Checkpoint
					if v.Law == "reach agreement" && s.Probe != "false" {
						w.Diagnosis = "never reached"
					}
					// Agreement is judged only for a history without an earlier
					// failure, so only a passing history earns the probe's entry.
					if v.Kind == "" && reached(s, c.Items)["saw-0"] {
						w.Reach = 1
					}
				}
			}
		} else {
			// "forced false" controls a candidate that enters the state.
			entered := strings.HasSuffix(w.Unit, "forced false")
			w.Kind = "calibration"
			for i := 0; i < len(w.Ran); i++ {
				if judge(w.Ran[i], nil).Kind != "" {
					break
				}
				if reached(s, w.Ran[i])["saw-0"] == entered {
					w.Kind = ""
					judge(w.Ran[i], nil)
					break
				}
			}
		}
		want = append(want, goracle.Observation[agreeObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

func agreementSpec(mode string, items ...[]int) synthSpec {
	s := synthSpec{ID: "a", Generated: true, Runs: 1, Alphabet: []int{1, 2}, Probe: mode, Measured: []string{"saw-0"}}
	for i, h := range items {
		s.Cases = append(s.Cases, synthCase{Name: fmt.Sprintf("h%d", i), Items: h})
	}
	return s
}

func claimedProbe(mode string) synthSpec {
	s := agreementSpec(mode, []int{0}, []int{1}, []int{0, 3})
	s.Reaches = []int{0}
	return s
}

var agreement = goracle.Property[synthSpec, agreeObs]{
	ID: "self.agreement",
	Law: goracle.Law{Name: "agreement",
		Statement: "A probe-bound state that disagrees with its prediction fails as law reach agreement at states, after a driver error and a violation, naming a probe never reached; only an agreed entry counts as reach; each forced control passes on the first clean candidate with the forced entry; a probe on an ended history panics in its caller.",
		Authority: "docs/reference.md Histories and reach (Probes, Predict, forced controls; a call after the driver returns panics); upstream law agreement",
		Limits:    "One probe-bound state saw-0 on generated sources. The driver can report the same state, including before a different violation."},
	Owns: []string{"property.go#Property.judge", "probe.go#Property.agreement", "probe.go#Property.probeControl", "probe.go#Probe"},
	Cases: []goracle.Case[synthSpec]{
		{Name: "driver claims missing probe", History: claimedProbe("never")},
		{Name: "driver claims false probe", History: claimedProbe("false")},
		{Name: "driver claims earlier failure", History: claimedProbe("agree")},
		{Name: "agreeing probe", History: agreementSpec("agree", []int{0}, []int{1}, []int{0, 3})},
		{Name: "probe never called", History: agreementSpec("never", []int{1}, []int{0}, []int{6, 0}, []int{3, 0})},
		{Name: "probe called false", History: agreementSpec("false", []int{0, 1}, []int{2})},
		{Name: "late probe", History: agreementSpec("late", []int{0}, []int{1})},
	},
	Generate: func(t *goracle.Tape) synthSpec {
		s := agreementSpec([]string{"agree", "never", "false"}[t.Intn(3)])
		for i := range 1 + t.Intn(3) {
			s.Cases = append(s.Cases, synthCase{Name: fmt.Sprintf("h%d", i), Items: genItems(t, []int{0, 1, 2, 3, 6})})
		}
		s.Alphabet = [][]int{{1, 2}, {0, 1}}[t.Intn(2)]
		return s
	},
	Runs: 12, Seeds: []uint64{1},
	ModelWithTrace: expectAgreement, Driver: driveAgreement,
	Check: func(_ synthSpec, got, want goracle.Trace[agreeObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "agreement"
		}
		return v
	},
	Calibrations: []goracle.Calibration[synthSpec, agreeObs]{
		{Name: "disagreement accepted", Case: "probe never called", Law: "agreement", Corrupt: func(tr goracle.Trace[agreeObs]) goracle.Trace[agreeObs] {
			tr[1].Value.Kind, tr[1].Value.Law, tr[1].Value.Checkpoint, tr[1].Value.Diagnosis = "", "", "", ""
			return tr
		}},
		{Name: "late probe ignored", Case: "late probe", Law: "agreement", Corrupt: func(tr goracle.Trace[agreeObs]) goracle.Trace[agreeObs] {
			tr[1].Value.Kind = ""
			return tr
		}},
	},
}

func TestSelfAgreement(t *testing.T) { t.Parallel(); agreement.Run(t) }
