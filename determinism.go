package goracle

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"github.com/chrisprijic/goracle/internal/data"
)

// determinism resolves each history once and records the plan twice, then
// compares the two recordings entry by entry: each observation, then where
// a controlled clock cut the trace, if one did, then the sorted sets of
// probes reached and entered, as upstream's repeatedRecord does
// (oracle-property.ts lines 1202 to 1236). No model, check or Predict
// runs. A recording error or driver error ends the unit with that error.
func (p *property[H, P, E]) determinism(u *unitState, histories []sample[H]) error {
	for _, s := range histories {
		plan, err := p.plan(u, s)
		if err != nil {
			return err
		}
		var runs [2]Trace
		for i := range runs {
			rec := record(u, p.spec.Driver, plan, nil, s.describe)
			if rec.err != nil {
				return rec.err
			}
			if rec.driverErr != nil {
				return rec.driverErr
			}
			var entered []string
			for probe, in := range rec.probes {
				if in {
					entered = append(entered, probe)
				}
			}
			slices.Sort(entered)
			if rec.cut != nil {
				rec.trace = append(rec.trace, Observation{Checkpoint: "clock", Value: clockCut(rec.cut.at)})
			}
			runs[i] = append(rec.trace, Observation{Checkpoint: "probes", Value: probeRecord{
				Reached: slices.Sorted(maps.Keys(rec.probes)),
				Entered: entered,
			}})
		}
		if err := compareRuns(runs[0], runs[1]); err != nil {
			err.property, err.history, err.text = p.spec.ID, s.name, s.text()
			return err
		}
	}
	return nil
}

// clockCut is where a controlled clock cut a recording. Its own type keeps
// it apart from a driver's observation of an int at checkpoint clock.
type clockCut int

// probeRecord is the probe calls of one recording, in sorted order.
type probeRecord struct{ Reached, Entered []string }

// compareRuns returns the first index where the two recordings differ, by
// checkpoint and by data equality, so map order never counts. It renders
// only that pair, each side with its checkpoint cut to 2000 bytes as
// upstream cuts it (oracle-property.ts line 1584), and says why two sides
// that print alike differ.
func compareRuns(first, second Trace) *determinismError {
	i := 0
	for i < min(len(first), len(second)) && first[i].Checkpoint == second[i].Checkpoint && data.Equal(first[i].Value, second[i].Value) {
		i++
	}
	if i == len(first) && i == len(second) {
		return nil
	}
	side := func(tr Trace) string {
		if i == len(tr) {
			return "nothing"
		}
		return data.Cap(tr[i].Checkpoint + " " + data.Display(tr[i].Value))
	}
	e := &determinismError{index: i, first: side(first), second: side(second)}
	if i < len(first) {
		e.checkpoint = first[i].Checkpoint
	}
	if e.first == e.second {
		a, b := first[i], second[i]
		ea, _ := data.Encode(a.Value)
		eb, _ := data.Encode(b.Value)
		e.note = "The runs differ past the text shown.\n"
		if a.Checkpoint == b.Checkpoint && bytes.Equal(ea, eb) {
			e.note = fmt.Sprintf("The values print alike but are a %T and a %T.\n", a.Value, b.Value)
		}
	}
	return e
}

// determinismError is two recordings of one plan that differ.
type determinismError struct {
	property, history, text string
	index                   int
	// checkpoint is the first run's checkpoint at index, if it has one.
	checkpoint    string
	first, second string
	// note says why two sides that print alike differ.
	note string
}

func (e *determinismError) Error() string {
	at := fmt.Sprintf("observation %d", e.index)
	if e.checkpoint != "" {
		at += fmt.Sprintf(" (%q)", e.checkpoint)
	}
	return fmt.Sprintf("%s: two runs of %q recorded different traces at %s.\nFirst run:  %s\nSecond run: %s\n%sHistory: %s\n"+
		"A driver records relations, such as before and after or same and different, instead of clock readings or random IDs.",
		e.property, e.history, at, e.first, e.second, e.note, e.text)
}
