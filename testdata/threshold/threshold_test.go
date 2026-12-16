package threshold

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

// ORACLES_FIXTURE picks the variant of the property that a gap check test
// needs. The default is a strong oracle.
func TestAllowed(t *testing.T) {
	p := goracle.Property[int, goracle.Trace]{
		ID:        "positive",
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "Allowed documentation", Limits: "Zero only."},
		Owns:      []string{"threshold.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label: func(n int) string {
			if n == 1 {
				return "broken"
			}
			return "zero"
		},
		Model: func(n int, _ goracle.Trace) goracle.Trace {
			return goracle.Trace{{Checkpoint: "strict", Value: n >= 1}}
		},
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("strict", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
		// A unit's timeout keeps a timer pending, and while one is pending
		// the Go runtime reports no deadlock, so a gap check would see a
		// deadlocked mutant as a timeout.
		Timeout: goracle.NoTimeout,
	}
	switch os.Getenv("ORACLES_FIXTURE") {
	case "random":
		p.Histories = goracle.Generated[int]{Arbitrary: gen.Constant(0), Runs: 1}
	case "broken":
		p.Driver = func(_ context.Context, n int, observe goracle.Observe) error {
			observe("strict", Allowed(n))
			return errors.New("broken baseline")
		}
	case "sibling":
		p.Histories = goracle.Enumerated[int]{Cases: []int{0, 1}}
		p.Model = func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "strict", Value: false}} }
	case "weak":
		p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation { return nil }
	case "blind":
		p.Histories = goracle.Enumerated[int]{Cases: []int{3}}
	case "once":
		p.Driver = func(_ context.Context, n int, observe goracle.Observe) error {
			if !Allowed(n) {
				observe("strict", false)
				return nil
			}
			err := os.Mkdir(os.Getenv("ORACLES_MARKER"), 0o700)
			if err != nil && !os.IsExist(err) {
				return err
			}
			observe("strict", err == nil)
			return nil
		}
	case "file":
		p.Owns = []string{"threshold.go"}
	case "label":
		// Only the first process, which is the plain baseline run, labels
		// the case with a space. Go writes that space as the underscore
		// the later runs use, so the plain run's unit is another unit
		// under the same test name.
		label := "zero_one"
		if os.Mkdir(os.Getenv("ORACLES_MARKER"), 0o700) == nil {
			label = "zero one"
		}
		p.Label = func(int) string { return label }
	case "outside":
		defer fmt.Print("output with no newline")
		t.Error("fails outside its units")
	case "setup":
		t.Run("setup", func(t *testing.T) { t.Error("setup failed") })
		runElsewhere(t, p)
		return
	case "crash":
		p.Driver = func(_ context.Context, n int, observe goracle.Observe) error {
			if Allowed(n) {
				panic("unexpected")
			}
			observe("strict", false)
			return nil
		}
	}
	goracle.Run(t, p)
}

func TestOrdinary(t *testing.T) {
	if Allowed(0) {
		t.Error("zero admitted")
	}
}
