package cut

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

func property(id string, n int) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        id,
		Law:       goracle.Law{Statement: "No number is allowed.", Authority: "cut fixture", Limits: "One number."},
		Owns:      []string{"cut.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{n}},
		Label:     func(int) string { return "case" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: false}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	}
}

// TestGood gives Allowed a negative number, on which n >= 0 ends as n > 0
// does.
func TestGood(t *testing.T) { goracle.Run(t, property("good", -1)) }

// TestOutside gives Allowed zero, on which n >= 0 spins, and fails outside
// its units.
func TestOutside(t *testing.T) {
	goracle.Run(t, property("outside", 0))
	t.Error("fails outside its units")
}
