// Find promises the first matching index even when several keys tie.
//
//	search.Find(ctx, []int{1, 2, 2}, 2) // → 1
//	search.Find(ctx, []int{1, 2, 2}, 3) // → -1
//
// A scan gives the first match independently of the binary search. The
// domain covers sorted integer slices of length at most 32.
package search_test

import (
	"runtime"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/examples/search"
)

type query struct {
	Values []int
	Key    int
}

var lookup = goracle.Property[query, int]{
	ID:             "lookup",
	Law:            goracle.Law{Name: "first match", Statement: "Find returns the first matching index or -1 without panicking.", Authority: "Find documentation", Limits: "Sorted slices with up to 32 values."},
	Owns:           []string{"find.go#Find"},
	WorkRatio:      1.25,
	ProbeHistories: map[string]goracle.ProbeHistories{"found": {NotEntered: "empty"}},
	Predict:        func(h query) map[string]bool { return map[string]bool{"found": slices.Contains(h.Values, h.Key)} },
	Histories: goracle.GeneratedHistories[query]{
		FixedSeeds: []uint64{8}, Runs: 50,
		States: []string{"found"},
		Probes: map[string]string{"found": "search#found"},
		Fixed: []goracle.FixedHistory[query]{
			{Name: "empty"},
			{Name: "ties", History: query{[]int{1, 2, 2}, 2}, Enters: []string{"found"}},
			{Name: "absent between keys", History: query{[]int{1, 3}, 2}},
		},
		Arbitrary: func(t *goracle.Tape) query {
			q := query{make([]int, t.Intn(32)), t.Intn(10)}
			for i := range q.Values {
				q.Values[i] = t.Intn(10)
			}
			slices.Sort(q.Values)
			return q
		},
		Constructed: []goracle.ConstructedHistory[query]{{Name: "insert key", Enters: []string{"found"}, Build: func(h query) query {
			h.Values = append(h.Values, h.Key)
			slices.Sort(h.Values)
			return h
		}}},
	},
	Driver: func(h query, r *goracle.Recorder[int]) error {
		defer func() {
			if v := recover(); v != nil {
				if _, ok := v.(runtime.Error); !ok {
					panic(v)
				}
				r.Observe("runtime panic", 0)
			}
		}()
		r.Observe("index", search.Find(r.Context(), h.Values, h.Key))
		return nil
	},
	Model: func(h query) goracle.Trace[int] {
		return goracle.Trace[int]{{Checkpoint: "index", Value: slices.Index(h.Values, h.Key)}}
	},
	Calibrations: []goracle.Calibration[query, int]{{Name: "last equal key", Law: "first match", History: "ties", Corrupt: func(trace goracle.Trace[int]) goracle.Trace[int] {
		trace[0].Value = 2
		return trace
	}}, {Name: "out of range", Law: "first match", History: "empty", Corrupt: func(goracle.Trace[int]) goracle.Trace[int] {
		return goracle.Trace[int]{{Checkpoint: "runtime panic"}}
	}}},
}

func TestLookup(t *testing.T) { lookup.Run(t) }
