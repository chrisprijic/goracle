package goracle_test

import (
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"go.ymotongpoo.com/pbt"
)

var firstZero = goracle.Property[[]int, int]{
	ID:   "first-zero",
	Owns: []string{"schedule.go#ForwardCut"},
	Law:  goracle.Law{Name: "first match", Statement: "Return the first zero's index or -1 if absent."},
	Histories: goracle.DiscoveryHistories[[]int]{
		Arbitrary:  pbt.SliceOfN(pbt.IntRange(-2, 2), 0, 20),
		Runs:       20,
		FixedSeeds: []uint64{1},
		Fixed:      []goracle.FixedHistory[[]int]{{Name: "two matches", History: []int{1, 0, 0}}},
	},
	Model: func(h []int) goracle.Trace[int] {
		return goracle.Trace[int]{{Checkpoint: "index", Value: slices.Index(h, 0)}}
	},
	Driver: func(h []int, r *goracle.Recorder[int]) error {
		r.Observe("index", goracle.ForwardCut(h, 0, 0, func(a, b int) bool { return a == b }))
		return nil
	},
}

func TestFirstZero(t *testing.T) { firstZero.Run(t) }
