package foreign

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/route"
)

// drains is one history: Drain(3), then the marked comparison.
func drains() error {
	left := Drain(3)
	return goracle.AtCheckpoint("drains", "left", func() error {
		if left != 0 {
			return fmt.Errorf("Drain(3) left %d", left)
		}
		return nil
	})
}

// TestDrain judges Drain(3) on one route, then passes a history on
// another. FOREIGN names the steps. "fixed" and "random" name the first
// route. "reduce" fails on a random seed, reproduces on a fixed seed, then
// ends the process. "panic" panics once a failure is kept, and "fault"
// runs the unit as a fault unit.
func TestDrain(t *testing.T) {
	steps := os.Getenv("FOREIGN")
	unit := goracle.CustomUnit{Name: "main", Run: func(_ context.Context, c *goracle.Campaign) error {
		first, then := route.FixedSeed, route.RandomSeed
		if steps == "random" || steps == "reduce" {
			first, then = then, first
		}
		c.RegisterRoute(first)
		failed := c.Run(3, nil, drains)
		c.RegisterRoute(then)
		switch {
		case !failed:
		case steps == "reduce":
			c.Run(3, nil, drains)
			os.Exit(3)
		case steps == "panic":
			panic("the runner broke")
		}
		c.Run(0, nil, func() error { return nil })
		return nil
	}}
	if steps == "fault" {
		unit.Fault = "leaves one"
	}
	goracle.Run(t, goracle.Custom{
		ID:    "drain",
		Law:   goracle.Law{Statement: "Drain leaves nothing.", Authority: "Drain documentation", Limits: "Drain(3) only."},
		Owns:  []string{"foreign.go#Drain"},
		Units: []goracle.CustomUnit{unit},
	})
}
