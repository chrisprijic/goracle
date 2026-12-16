package state

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestStep calls Step and observes only that TestPrime of another file ran
// first, so no mutant of Step fails it.
func TestStep(t *testing.T) {
	goracle.Run(t, property("step", "step.go#Step", func(_ context.Context, n int, observe goracle.Observe) error {
		Step(n)
		observe("primed", primed)
		return nil
	}))
}

// register runs d for a test of another file, so the unit's record names
// this file and not the one that declares the test.
func register(t *testing.T, d goracle.Declaration) { goracle.Run(t, d) }
