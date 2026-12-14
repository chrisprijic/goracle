package worker

import (
	"fmt"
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
		Histories: goracle.EnumeratedHistories[[]int]{Enumerated: [][]int{{2, 3}}},
		Label:     func([]int) string { return "pair" },
		Model:     func([]int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "total", Value: 5}} },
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
		Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "remainder"}} },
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

// A custom campaign registers its route after its unit begins.
func TestLast(t *testing.T) {
	goracle.RunCampaign(t, "last", "pair", []string{"worker.go#Last"}, func(c *goracle.Campaign, _ goracle.RunConfig) error {
		c.Register(goracle.CaseRoute, 0)
		got := elsewhere(func() int { return Last([]int{2, 3}) })
		if err := c.Record(got); err != nil {
			return err
		}
		if got != 3 {
			return &goracle.Failure{Kind: goracle.LawViolation, Violation: goracle.Violation{Law: "last", Checkpoint: "last", Difference: fmt.Sprint(got)}}
		}
		return nil
	})
}
