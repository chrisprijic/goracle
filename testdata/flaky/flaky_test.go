package flaky

import (
	"context"
	"os"
	"strconv"
	"testing"

	"github.com/chrisprijic/goracle"
)

func property(id string, model func(int, goracle.Trace) goracle.Trace, driver func(context.Context, int, goracle.Observe) error) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        id,
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "flaky fixture", Limits: "Zero and one."},
		Owns:      []string{"flaky.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1}},
		Label:     func(n int) string { return strconv.Itoa(n) },
		Model:     model,
		Driver:    driver,
		Check:     goracle.Exact[int],
	}
}

// TestAllowed judges Allowed.
func TestAllowed(t *testing.T) {
	goracle.Run(t, property("allowed", func(n int, _ goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}}
	}, func(_ context.Context, n int, observe goracle.Observe) error {
		observe("allowed", Allowed(n))
		return nil
	}))
}

// TestFlaky observes whether its process is the first to run it since
// FLAKY_COUNTER was made, and with FLAKY_LINE set it observes Line.
func TestFlaky(t *testing.T) {
	first := false
	if path := os.Getenv("FLAKY_COUNTER"); path != "" {
		b, _ := os.ReadFile(path)
		first = len(b) == 0
		if err := os.WriteFile(path, append(b, '.'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	line := 0
	if os.Getenv("FLAKY_LINE") != "" {
		line = Line()
	}
	goracle.Run(t, property("flaky", func(_ int, trace goracle.Trace) goracle.Trace { return trace }, func(_ context.Context, n int, observe goracle.Observe) error {
		Allowed(n)
		observe("first", first)
		observe("line", line)
		return nil
	}))
}
