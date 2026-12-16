package state

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// primed is state the tests share: TestPrime sets it, and TestAllowed
// observes it.
var primed bool

func property(id string, driver func(context.Context, int, goracle.Observe) error) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        id,
		Law:       goracle.Law{Statement: "The tests run in order.", Authority: "state fixture", Limits: "Zero only."},
		Owns:      []string{"state.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "primed", Value: true}} },
		Driver:    driver,
		Check:     goracle.Exact[int],
	}
}

// TestPrime owns Allowed and never calls it, so it reaches no mutant.
func TestPrime(t *testing.T) {
	primed = true
	goracle.Run(t, property("prime", func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("primed", primed)
		return nil
	}))
}

// TestAllowed calls Allowed and observes only that TestPrime ran first,
// so no mutant of Allowed fails it.
func TestAllowed(t *testing.T) {
	goracle.Run(t, property("allowed", func(_ context.Context, n int, observe goracle.Observe) error {
		Allowed(n)
		observe("primed", primed)
		return nil
	}))
}
