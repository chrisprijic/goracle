package goracle

import (
	"fmt"
	"maps"
	"slices"

	"github.com/chrisprijic/goracle/internal/data"
)

// determinism resolves each history once and records the plan twice, then
// compares the two recordings entry by entry: each observation, then the
// sorted sets of probes reached and entered, as upstream's repeatedRecord
// does (oracle-property.ts lines 1202 to 1236). No model, check or Predict
// runs. A recording error or driver error ends the unit with that error.
func (p *property[H, P, E]) determinism(u *unitState, histories []sample[H]) error {
	for _, s := range histories {
		if u.expired() {
			return nil
		}
		plan, err := p.plan(s)
		if err != nil {
			return err
		}
		var runs [2]Trace
		for i := range runs {
			if u.expired() {
				return nil
			}
			rec := record(u, p.spec.Driver, plan, s.describe)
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

// probeRecord is the probe calls of one recording, in sorted order.
type probeRecord struct{ Reached, Entered []string }

// compareRuns returns the first index where the two recordings differ, by
// checkpoint and by data equality, so map order never counts.
func compareRuns(first, second Trace) *determinismError {
	for i := range max(len(first), len(second)) {
		e := &determinismError{index: i, first: "nothing", second: "nothing"}
		var a, b *Observation
		if i < len(first) {
			a = &first[i]
			e.checkpoint, e.first = a.Checkpoint, a.Checkpoint+" "+data.Display(a.Value)
		}
		if i < len(second) {
			b = &second[i]
			e.second = b.Checkpoint + " " + data.Display(b.Value)
		}
		if a == nil || b == nil || a.Checkpoint != b.Checkpoint || !data.Equal(a.Value, b.Value) {
			return e
		}
	}
	return nil
}

// determinismError is two recordings of one plan that differ.
type determinismError struct {
	property, history, text string
	index                   int
	// checkpoint is the first run's checkpoint at index, if it has one.
	checkpoint    string
	first, second string
}

func (e *determinismError) Error() string {
	at := fmt.Sprintf("observation %d", e.index)
	if e.checkpoint != "" {
		at += fmt.Sprintf(" (%q)", e.checkpoint)
	}
	return fmt.Sprintf("%s: two runs of %q recorded different traces at %s.\nFirst run:  %s\nSecond run: %s\nHistory: %s\n"+
		"A driver records relations, such as before and after or same and different, instead of clock readings or random IDs.",
		e.property, e.history, at, e.first, e.second, e.text)
}
