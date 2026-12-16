package state

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestTwice shares no state with the other tests, so a mutant of Twice
// needs only it.
func TestTwice(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "twice",
		Law:       goracle.Law{Statement: "Twice doubles.", Authority: "state fixture", Limits: "One only."},
		Owns:      []string{"twice.go#Twice"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "twice", Value: 2 * n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("twice", Twice(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
