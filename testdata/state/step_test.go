package state

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestStep calls Step and observes only that TestPrime of another file ran
// first, so no mutant of Step fails it.
func TestStep(t *testing.T) {
	p := property("step", func(_ context.Context, n int, observe goracle.Observe) error {
		Step(n)
		observe("primed", primed)
		return nil
	})
	p.Owns = []string{"step.go#Step"}
	goracle.Run(t, p)
}
