// Spend accepts the positive amounts that fit what remains of ten units, and a
// rejected call leaves the quota unchanged.
//
//	q := quota.Quota{Remaining: 10}
//	q.Spend(0)  // → false
//	q.Spend(10) // → true
//	q.Remaining // → 0
//
// The model keeps its own balance.
package quota_test

import (
	"context"
	"testing"

	"example.org/quota"
	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

type result struct {
	Accepted bool
	Left     int
}

func TestSpend(t *testing.T) {
	goracle.Run(t, goracle.Property[[]int, goracle.Trace]{
		ID: "spend",
		Law: goracle.Law{
			Statement: "For every sequence of amounts, Spend accepts exactly the positive amounts that fit what remains, and a rejected call leaves the quota unchanged.",
			Authority: "Quota.Spend documentation",
			Limits:    "One caller, and ten units.",
		},
		Owns: []string{"quota.go#Quota.Spend"},
		Histories: goracle.Generated[[]int]{
			Runs:       200,
			FixedSeeds: []uint64{1, 2},
			Arbitrary:  gen.Slice(gen.Integer(-2, 12), 0, 6),
		},
		Model: func(amounts []int, _ goracle.Trace) goracle.Trace {
			var want goracle.Trace
			budget := quota.Quota{Remaining: 10}
			for _, amount := range amounts {
				ok := budget.Spend(amount)
				want = append(want, goracle.Observation{Checkpoint: "spend", Value: result{ok, budget.Remaining}})
			}
			return want
		},
		Driver: func(_ context.Context, amounts []int, observe goracle.Observe) error {
			q := quota.Quota{Remaining: 10}
			for _, amount := range amounts {
				ok := q.Spend(amount)
				observe("spend", result{ok, q.Remaining})
			}
			return nil
		},
		Check: goracle.Exact[[]int],
	})
}
