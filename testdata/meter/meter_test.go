package meter

import (
	"context"
	"os"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

func TestWork(t *testing.T) {
	p := goracle.Property[int, goracle.Trace]{
		ID:        "shortcut",
		Law:       goracle.Law{Statement: "Sum returns its argument.", Authority: "Sum documentation", Limits: "Zero only."},
		Owns:      []string{"meter.go#Sum"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "sum", Value: n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("sum", Sum(n))
			return nil
		},
		Check: goracle.Exact[int],
	}
	if os.Getenv("METER_BOUND") != "" {
		p.Work.Ratio = 1.1
	}
	goracle.Run(t, p)
}

func TestProgress(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "finish",
		Law:       goracle.Law{Statement: "Stop counts down to zero.", Authority: "Stop documentation", Limits: "One only."},
		Owns:      []string{"meter.go#Stop"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "remainder", Value: 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("remainder", Stop(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
