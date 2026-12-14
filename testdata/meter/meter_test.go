package meter

import (
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestWork(t *testing.T) {
	p := goracle.Property[int, int]{
		ID: "shortcut", Law: goracle.Law{Name: "identity"}, Owns: []string{"meter.go#Sum"},
		Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "sum"}} },
		Driver:    func(n int, r *goracle.Recorder[int]) error { r.Observe("sum", Sum(n)); return nil },
	}
	if os.Getenv("METER_BOUND") != "" {
		p.WorkRatio = 1.1
	}
	p.Run(t)
}

func TestProgress(t *testing.T) {
	p := goracle.Property[int, int]{
		ID: "finish", Law: goracle.Law{Name: "countdown"}, Owns: []string{"meter.go#Stop"},
		Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "remainder"}} },
		Driver:    func(n int, r *goracle.Recorder[int]) error { r.Observe("remainder", Stop(n)); return nil },
	}
	p.Run(t)
}
