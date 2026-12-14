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
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/examples/queryids"
)

func record(ids []string, checkpoint string, r *goracle.Recorder[string]) error {
	s, err := queryids.Encode(ids)
	if err == nil {
		r.Observe(checkpoint, string(s))
	}
	return err
}

var empty = goracle.Property[[]string, string]{
	ID: "empty-array",
	Law: goracle.Law{Name: "empty array", Statement: "With no IDs the response is [].",
		Authority: "queryids.Encode documentation", Limits: "Absent and empty ID lists."},
	Owns:      []string{"queryids.go#Encode"},
	Histories: goracle.EnumeratedHistories[[]string]{Enumerated: [][]string{nil, {}}},
	Label: func(ids []string) string {
		if ids == nil {
			return "absent"
		}
		return "empty"
	},
	Driver: func(ids []string, r *goracle.Recorder[string]) error { return record(ids, "response", r) },
	Model: func([]string) goracle.Trace[string] {
		return goracle.Trace[string]{{Checkpoint: "response", Value: "[]"}}
	},
	Calibrations: []goracle.Calibration[[]string, string]{
		{Name: "null array", History: "absent", Law: "empty array", Corrupt: func(t goracle.Trace[string]) goracle.Trace[string] { t[0].Value = "null"; return t }},
	},
}

var order = goracle.Property[[]string, string]{
	ID: "reverse-order",
	Law: goracle.Law{Name: "order independence", Statement: "Reversing the IDs preserves the response.",
		Authority: "queryids.Encode documentation", Limits: "Reversals of up to eight IDs from a, b and c."},
	Owns: []string{"queryids.go#Encode"},
	Histories: goracle.GeneratedHistories[[]string]{
		Fixed: []goracle.FixedHistory[[]string]{{Name: "repeated", History: []string{"a", "a", "b"}}},
		Arbitrary: func(t *goracle.Tape) []string {
			ids := make([]string, t.Intn(9))
			for i := range ids {
				ids[i] = string(rune('a' + t.Intn(3)))
			}
			return ids
		},
		FixedSeeds: []uint64{42}, Runs: 100,
	},
	Driver: func(ids []string, r *goracle.Recorder[string]) error {
		reversed := slices.Clone(ids)
		slices.Reverse(reversed)
		if err := record(ids, "original", r); err != nil {
			return err
		}
		return record(reversed, "reversed", r)
	},
	Relation: func(_ []string, original, reversed goracle.Observation[string]) *goracle.Violation {
		return goracle.Differs(reversed.Checkpoint, "", reversed.Value, original.Value)
	},
	Calibrations: []goracle.Calibration[[]string, string]{
		{Name: "drop a duplicate", History: "repeated", Law: "order independence", Corrupt: func(t goracle.Trace[string]) goracle.Trace[string] { t[1].Value = `["a","b"]`; return t }},
	},
}

func TestContract(t *testing.T)        { empty.Run(t) }
func TestHistoryRelation(t *testing.T) { order.Run(t) }
