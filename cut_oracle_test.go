// ForwardCut allows a repeat or a skip, but never a return to an earlier state.
//
//	ForwardCut([]int{1, 0, 1}, 1, 1, equal) // → 2
package goracle_test

import (
	"testing"

	g "github.com/chrisprijic/goracle"
)

type cutQuery struct {
	States         []int
	From, Observed int
}

func TestCutOrder(t *testing.T) {
	p := g.Property[cutQuery, int]{
		ID:   "cut-order",
		Owns: []string{"schedule.go#ForwardCut"},
		Law: g.Law{
			Name:      "first eligible",
			Statement: "Return the earliest matching position at or after the lower bound, or -1 if none exists.",
			Authority: "ForwardCut",
			Limits:    "Equality of small integers, up to eight states.",
		},
		Cases: []g.Case[cutQuery]{
			{Name: "repeat", History: cutQuery{[]int{1, 1}, 0, 1}},
			{Name: "skip", History: cutQuery{[]int{1, 0, 1}, 1, 1}},
			{Name: "past", History: cutQuery{[]int{1}, 1, 1}},
			{Name: "before", History: cutQuery{[]int{1}, -1, 1}},
			{Name: "empty"},
		},
		Seeds: []uint64{17}, Runs: 100,
		Generate: func(t *g.Tape) cutQuery {
			q := cutQuery{From: t.Intn(11) - 1, Observed: t.Intn(3)}
			for range t.Intn(9) {
				q.States = append(q.States, t.Intn(3))
			}
			return q
		},
		Model: func(q cutQuery) g.Trace[int] {
			pos := -1
			for i := len(q.States) - 1; i >= 0; i-- {
				if i >= q.From && q.States[i] == q.Observed {
					pos = i
				}
			}
			return g.Trace[int]{{Checkpoint: "position", Value: pos}}
		},
		Driver: func(q cutQuery, r *g.Recorder[int]) error {
			defer func() {
				if recover() != nil {
					r.Observe("panic", 0)
				}
			}()
			r.Observe("position", g.ForwardCut(q.States, q.Observed, q.From, func(a, b int) bool { return a == b }))
			return nil
		},
		Calibrations: []g.Calibration[cutQuery, int]{{Name: "lost first match", Case: "repeat", Law: "first eligible", Corrupt: func(t g.Trace[int]) g.Trace[int] { t[0].Value = 1; return t }}},
	}
	p.Run(t)
}
