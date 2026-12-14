// An implicit queue uses the prefix before the first separator. Compare callbacks from
// fresh schedulers with implicit queues and one explicit queue.
//
//	s := goracle.ScheduleFrom([]uint{1}) // → one choice
//	s.Schedule("", "job\t0", first)
//	s.Schedule("", "job\t1", second)
//	s.Step() // → first runs, one task remains
package goracle_test

import (
	"testing"

	g "github.com/chrisprijic/goracle"
)

type queueLabels struct{ First, Second string }

func firstCallback(queue string, labels queueLabels) (first int) {
	defer func() {
		if recover() != nil {
			first = -1
		}
	}()
	s := g.ScheduleFrom([]uint{1})
	first = -1
	s.Schedule(queue, labels.First, func() { first = 0 })
	s.Schedule(queue, labels.Second, func() { first = 1 })
	s.Step()
	return first
}

func TestFirstWord(t *testing.T) {
	p := g.Property[queueLabels, int]{
		ID: "first-word",
		Law: g.Law{
			Name:      "whitespace",
			Statement: "Both schedulers release a callback. Labels sharing the prefix before the first whitespace, including an empty prefix, select the same first callback as one explicit queue.",
			Authority: "docs/reference.md Logical time.",
			Limits:    "Two callbacks, one choice, no separator, leading or internal space, tab, newline or nonbreaking space.",
		},
		Owns: []string{"schedule.go#Scheduler.Schedule", "schedule.go#ScheduleFrom", "schedule.go#Scheduler.Step"},
		Cases: []g.Case[queueLabels]{
			{Name: "whole label", History: queueLabels{"job", "job 0"}},
			{Name: "leading space", History: queueLabels{" job 0", " other 1"}},
			{Name: "space", History: queueLabels{"job 0", "job 1"}},
			{Name: "tab", History: queueLabels{"job\t0", "job\t1"}},
			{Name: "newline", History: queueLabels{"job\n0", "job\n1"}},
			{Name: "nonbreaking space", History: queueLabels{"job\u00a00", "job\u00a01"}},
		},
		Driver: func(labels queueLabels, r *g.Recorder[int]) error {
			r.Observe("explicit", firstCallback("job", labels))
			r.Observe("implicit", firstCallback("", labels))
			return nil
		},
		Relation: func(_ queueLabels, a, b g.Observation[int]) *g.Violation {
			if a.Value < 0 || b.Value < 0 {
				return &g.Violation{Checkpoint: "implicit", Difference: "valid labels did not release a callback"}
			}
			return g.Differs("implicit", "", b.Value, a.Value)
		},
		Calibrations: []g.Calibration[queueLabels, int]{{Name: "wrong first callback", Case: "space", Law: "whitespace", Corrupt: func(t g.Trace[int]) g.Trace[int] { t[1].Value = 1; return t }}},
	}
	p.Run(t)
}
