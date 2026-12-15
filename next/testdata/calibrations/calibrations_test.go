// Package calibrations holds properties whose calibration units the
// runner's own tests check in a child go test.
package calibrations

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// last owes law l at checkpoint a: the last observation equals the
// history.
func last(h int, tr goracle.Trace, _ any) *goracle.Violation {
	var got any
	if len(tr) > 0 {
		got = tr[len(tr)-1].Value
	}
	return goracle.Differs[any]("a", "l", got, h)
}

// observing observes the history plus add at checkpoint a, after it marks
// state big for a history of 100 or more.
func observing(add int) goracle.Driver[int] {
	return func(_ context.Context, h int, observe goracle.Observe) error {
		if h >= 100 {
			observe("reach", "big")
		}
		observe("a", h+add)
		return nil
	}
}

// plusOne adds one to every observation at checkpoint a.
func plusOne(tr goracle.Trace, _ int) (goracle.Trace, bool) {
	for i, o := range tr {
		if o.Checkpoint == "a" {
			tr[i].Value = o.Value.(int) + 1
		}
	}
	return tr, true
}

// generated is a property over 0 to 199 whose construction c builds 100 to
// 199 from its base, so it enters big.
func generated(id string, calibrations ...goracle.Calibration[int]) goracle.Property[int, any] {
	return goracle.Property[int, any]{
		ID: id, Law: law, Owns: []string{"x.go"},
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 199), FixedSeeds: []uint64{1}, Bases: 1,
			States:      []goracle.State{{Name: "big"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"big"}, Build: func(h int) int { return h%100 + 100 }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "low", History: 1}, {Name: "claims big", History: 2, Enters: []string{"big"}}},
		},
		Model:        func(int, goracle.Trace) any { return nil },
		Driver:       observing(0),
		Check:        last,
		Calibrations: calibrations,
	}
}

func TestBound(t *testing.T) {
	goracle.Run(t, generated("bound",
		goracle.Calibration[int]{Name: "on fixed", Law: "l", History: goracle.Fixed("low"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "on built", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Mutant(observing(1))},
		goracle.Calibration[int]{Name: "unentered", Law: "l", History: goracle.Fixed("claims big"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "no change", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Corrupt(func(tr goracle.Trace, h int) (goracle.Trace, bool) {
			return tr, h < 0
		})},
	))
}

// TestSelectors registers nothing: each declaration has one bad selector.
func TestSelectors(t *testing.T) {
	cases := goracle.Property[int, any]{
		ID: "cases", Law: law, Owns: []string{"x.go"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Model:     func(int, goracle.Trace) any { return nil },
		Driver:    observing(0),
		Check:     last,
		Calibrations: []goracle.Calibration[int]{
			{Name: "built", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Corrupt(plusOne)},
		},
	}
	outside := cases
	outside.ID = "outside"
	outside.Calibrations = []goracle.Calibration[int]{{Name: "far", Law: "l", History: goracle.At(1), Fault: goracle.Corrupt(plusOne)}}
	goracle.Run(t, cases, outside,
		generated("kind", goracle.Calibration[int]{Name: "first", Law: "l", History: goracle.At(0), Fault: goracle.Corrupt(plusOne)}),
		generated("absent", goracle.Calibration[int]{Name: "gone", Law: "l", History: goracle.Fixed("nope"), Fault: goracle.Corrupt(plusOne)}),
		generated("empty", goracle.Calibration[int]{Name: "any", Law: "l", History: goracle.Fixed("low"), Difference: goracle.Contains(""), Fault: goracle.Corrupt(plusOne)}),
	)
}
