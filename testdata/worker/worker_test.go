package worker

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

// elsewhere runs production code off the driver goroutine and joins it.
func elsewhere(f func() int) int {
	done := make(chan int)
	go func() { done <- f() }()
	return <-done
}

// TestTotal leaves a goroutine running on WORKER_FIXTURE=leak, as a
// shared HTTP client's idle connection does.
func TestTotal(t *testing.T) {
	goracle.Run(t, goracle.Property[[]int, goracle.Trace]{
		ID:        "total",
		Law:       goracle.Law{Statement: "Total adds every number.", Authority: "Total documentation", Limits: "One pair."},
		Owns:      []string{"worker.go#Total"},
		Histories: goracle.Enumerated[[]int]{Cases: [][]int{{2, 3}}},
		Label:     func([]int) string { return "pair" },
		Model:     func([]int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "total", Value: 5}} },
		Driver: func(_ context.Context, xs []int, observe goracle.Observe) error {
			if os.Getenv("WORKER_FIXTURE") == "leak" {
				go func() { select {} }()
			}
			observe("total", elsewhere(func() int {
				if os.Getenv("WORKER_FIXTURE") == "broken" {
					panic("broken baseline")
				}
				return Total(xs)
			}))
			return nil
		},
		Check: goracle.Exact[[]int],
	})
}

func TestDrain(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "drain",
		Law:       goracle.Law{Statement: "Drain counts down to zero.", Authority: "Drain documentation", Limits: "One only."},
		Owns:      []string{"worker.go#Drain"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "remainder", Value: 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			if os.Getenv("WORKER_FIXTURE") == "spawn" {
				observe("remainder", Spawn(n))
				return nil
			}
			observe("remainder", elsewhere(func() int { return Drain(n) }))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
