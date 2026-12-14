package worker

import (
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

func TestTotal(t *testing.T) {
	goracle.Property[[]int, int]{
		ID: "total", Law: goracle.Law{Name: "sum"}, Owns: []string{"worker.go#Total"},
		Cases: []goracle.Case[[]int]{{Name: "pair", History: []int{2, 3}}},
		Model: func([]int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "total", Value: 5}} },
		Driver: func(xs []int, r *goracle.Recorder[int]) error {
			r.Observe("total", elsewhere(func() int {
				if os.Getenv("WORKER_FIXTURE") == "broken" {
					panic("broken baseline")
				}
				return Total(xs)
			}))
			return nil
		},
	}.Run(t)
}

func TestDrain(t *testing.T) {
	goracle.Property[int, int]{
		ID: "drain", Law: goracle.Law{Name: "countdown"}, Owns: []string{"worker.go#Drain"},
		Cases: []goracle.Case[int]{{Name: "one", History: 1}},
		Model: func(int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "remainder"}} },
		Driver: func(n int, r *goracle.Recorder[int]) error {
			if os.Getenv("WORKER_FIXTURE") == "spawn" {
				r.Observe("remainder", Spawn(n))
				return nil
			}
			r.Observe("remainder", elsewhere(func() int { return Drain(n) }))
			return nil
		},
	}.Run(t)
}
