// The wait after failed attempt n is Base doubled once for each earlier
// failure, and never more than Max.
//
//	p := retry.Policy{Base: time.Second, Max: 30 * time.Second}
//	p.Wait(3) // → 4s
//	p.Wait(9) // → 30s
package retry_test

import (
	"context"
	"testing"
	"time"

	"example.org/retry"
	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func TestWait(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID: "wait",
		Law: goracle.Law{
			Statement: "For every attempt from 1 to 80, the wait is Base doubled once for each earlier failure, and never more than Max.",
			Authority: "Policy.Wait documentation",
			Limits:    "One policy: a second, and at most 30 seconds.",
		},
		Owns: []string{"retry.go#Policy.Wait"},
		Histories: goracle.Generated[int]{
			Runs:       200,
			FixedSeeds: []uint64{1, 2},
			Arbitrary:  gen.Integer(1, 80),
		},
		Model: func(n int, _ goracle.Trace) goracle.Trace {
			wait := time.Second
			for i := 1; i < n && wait < 30*time.Second; i++ {
				wait *= 2
			}
			return goracle.Trace{{Checkpoint: "wait", Value: min(wait, 30*time.Second)}}
		},
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("wait", retry.Policy{Base: time.Second, Max: 30 * time.Second}.Wait(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
