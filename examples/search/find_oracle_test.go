// Find promises the first matching index even when several keys tie.
//
//	search.Find(ctx, []int{1, 2, 2}, 2) // → 1
//	search.Find(ctx, []int{1, 2, 2}, 3) // → -1
//
// A scan gives the first match independently of the binary search. The
// domain covers sorted integer slices of length at most 32.
package search_test

import (
	"context"
	"runtime"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/examples/search"
	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

type query struct {
	Values []int
	Key    int
}

// sorted draws sorted slices and takes back only sorted ones.
var sorted = gen.MapBack(gen.Slice(gen.Integer(0, 9), 0, 32),
	func(v []int) []int { return slices.Sorted(slices.Values(v)) },
	func(v []int) ([]int, bool) { return v, slices.IsSorted(v) })

var queries = gen.Struct(
	gen.Field(func(q *query) *[]int { return &q.Values }, sorted),
	gen.Field(func(q *query) *int { return &q.Key }, gen.Integer(0, 9)),
)

var lookup = goracle.Property[query, goracle.Trace]{
	ID:   "lookup",
	Law:  goracle.Law{Statement: "Find returns the first matching index or -1 without panicking.", Authority: "Find documentation", Limits: "Sorted slices with up to 32 values."},
	Owns: []string{"find.go#Find"},
	Work: goracle.Work{Ratio: 1.25},
	Histories: goracle.Generated[query]{
		Arbitrary:  queries,
		FixedSeeds: []uint64{8}, Runs: 50,
		States: []goracle.State{{Name: "found", Probe: "search#found", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("empty")}}},
		Fixed: []goracle.FixedHistory[query]{
			{Name: "empty"},
			{Name: "ties", History: query{[]int{1, 2, 2}, 2}, Enters: []string{"found"}},
			{Name: "absent between keys", History: query{[]int{1, 3}, 2}},
		},
		Constructed: []goracle.ConstructedHistory[query]{{Name: "insert key", Enters: []string{"found"}, Build: func(h query) query {
			h.Values = append(h.Values[:min(len(h.Values), 31)], h.Key)
			slices.Sort(h.Values)
			return h
		}}},
	},
	Predict: func(h query) map[string]bool { return map[string]bool{"found": slices.Contains(h.Values, h.Key)} },
	// A runtime panic is a wrong answer, so the driver records it at the
	// index checkpoint instead of failing the history as a crash.
	Driver: func(ctx context.Context, h query, observe goracle.Observe) error {
		defer func() {
			if v := recover(); v != nil {
				if _, ok := v.(runtime.Error); !ok {
					panic(v)
				}
				observe("index", "runtime panic")
			}
		}()
		observe("index", search.Find(ctx, h.Values, h.Key))
		return nil
	},
	Model: func(h query, _ goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "index", Value: slices.Index(h.Values, h.Key)}}
	},
	Check: goracle.Exact[query],
	Calibrations: []goracle.Calibration[query]{
		{Name: "last equal key", Law: "index", History: goracle.Fixed("ties"), Fault: goracle.Corrupt(func(trace goracle.Trace, _ query) (goracle.Trace, bool) {
			trace[0].Value = 2
			return trace, true
		})},
		{Name: "out of range", Law: "index", History: goracle.Fixed("empty"), Fault: goracle.Corrupt(func(goracle.Trace, query) (goracle.Trace, bool) {
			return goracle.Trace{{Checkpoint: "index", Value: "runtime panic"}}, true
		})},
	},
}

func TestLookup(t *testing.T) { goracle.Run(t, lookup) }
