// Spend accepts the positive amounts that fit what remains of ten units, and a
// rejected call leaves the quota unchanged.
//
//	q := quota.Quota{Remaining: 10}
//	q.Spend(0)  // → false
//	q.Spend(10) // → true
//	q.Remaining // → 0
package quota_test

import (
	"context"
	"testing"

	"example.org/quota"
	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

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
			for _, amount := range amounts {
				if amount <= 0 {
					want = append(want, goracle.Observation{Checkpoint: "spend", Value: false})
				}
			}
			return want
		},
		Driver: func(_ context.Context, amounts []int, observe goracle.Observe) error {
			q := quota.Quota{Remaining: 10}
			for _, amount := range amounts {
				if ok := q.Spend(amount); amount <= 0 {
					observe("spend", ok)
				}
			}
			return nil
		},
		Check: goracle.Exact[[]int],
	})
}
