// Encode owes callers an array even with no IDs. Reversing the input
// must preserve the response, including repeated IDs.
//
//	queryids.Encode(nil) // → JSON [], nil
//	queryids.Encode([]string{"b", "a"}) // → JSON ["a","b"], nil
//
// Encode's public contract defines the wire form. Reversal compares two
// responses without assuming either one has the correct contents.
package queryids_test

import (
	"context"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/examples/queryids"
	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

func record(observe goracle.Observe, checkpoint string, ids []string) error {
	s, err := queryids.Encode(ids)
	if err == nil {
		observe(checkpoint, string(s))
	}
	return err
}

var empty = goracle.Property[[]string, goracle.Trace]{
	ID: "empty-array",
	Law: goracle.Law{Statement: "With no IDs the response is [].",
		Authority: "queryids.Encode documentation", Limits: "Absent and empty ID lists."},
	Owns:      []string{"queryids.go#Encode"},
	Histories: goracle.Enumerated[[]string]{Cases: [][]string{nil, {}}},
	Label: func(ids []string) string {
		if ids == nil {
			return "absent"
		}
		return "empty"
	},
	Driver: func(_ context.Context, ids []string, observe goracle.Observe) error {
		return record(observe, "response", ids)
	},
	Model: func([]string, goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "response", Value: "[]"}}
	},
	Check: goracle.Exact[[]string],
	Calibrations: []goracle.Calibration[[]string]{
		{Name: "null array", History: goracle.Labeled("absent"), Law: "response", Fault: goracle.Corrupt(func(t goracle.Trace, _ []string) (goracle.Trace, bool) {
			t[0].Value = "null"
			return t, true
		})},
	},
}

// The relation needs no model: the check compares the two responses the
// driver records.
var order = goracle.Property[[]string, struct{}]{
	ID: "reverse-order",
	Law: goracle.Law{Statement: "Reversing the IDs preserves the response.",
		Authority: "queryids.Encode documentation", Limits: "Reversals of up to eight IDs from a, b and c."},
	Owns: []string{"queryids.go#Encode"},
	Histories: goracle.Generated[[]string]{
		Fixed:      []goracle.FixedHistory[[]string]{{Name: "repeated", History: []string{"a", "a", "b"}}},
		Arbitrary:  gen.Slice(gen.ConstantFrom("a", "b", "c"), 0, 8),
		FixedSeeds: []uint64{42}, Runs: 100,
	},
	Driver: func(_ context.Context, ids []string, observe goracle.Observe) error {
		reversed := slices.Clone(ids)
		slices.Reverse(reversed)
		if err := record(observe, "original", ids); err != nil {
			return err
		}
		return record(observe, "reversed", reversed)
	},
	Model: func([]string, goracle.Trace) struct{} { return struct{}{} },
	Check: func(_ []string, trace goracle.Trace, _ struct{}) *goracle.Violation {
		original, reversed := goracle.Observed[string](trace, "original"), goracle.Observed[string](trace, "reversed")
		if len(original) != 1 || len(reversed) != 1 {
			return &goracle.Violation{Checkpoint: "reversed", Law: "order independence", Difference: "the driver did not record both responses"}
		}
		return goracle.Differs("reversed", "order independence", reversed[0], original[0])
	},
	Calibrations: []goracle.Calibration[[]string]{
		{Name: "drop a duplicate", History: goracle.Fixed("repeated"), Law: "order independence", Fault: goracle.Corrupt(func(t goracle.Trace, _ []string) (goracle.Trace, bool) {
			t[1].Value = `["a","b"]`
			return t, true
		})},
	},
}

func TestContract(t *testing.T)        { goracle.Run(t, empty) }
func TestHistoryRelation(t *testing.T) { goracle.Run(t, order) }
