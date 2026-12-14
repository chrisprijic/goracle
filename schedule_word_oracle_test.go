// Empty queue names use the label's first word. Compare callbacks from
// fresh schedulers with implicit queues and explicit "job" queues.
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

func firstCallback(queue, sep string) int {
	s := g.ScheduleFrom([]uint{1})
	first := -1
	s.Schedule(queue, "job"+sep+"0", func() { first = 0 })
	s.Schedule(queue, "job"+sep+"1", func() { first = 1 })
	s.Step()
	return first
}

func TestFirstWord(t *testing.T) {
	p := g.Property[string, int]{
		ID: "first-word",
		Law: g.Law{
			Name:      "whitespace",
			Statement: "For labels sharing the first word, implicit queues and that explicit queue select the same first callback.",
			Authority: "docs/reference.md Logical time.",
			Limits:    "Two callbacks, one choice, internal space, tab, newline or nonbreaking space.",
		},
		Owns:  []string{"schedule.go#Scheduler.Schedule", "schedule.go#ScheduleFrom", "schedule.go#Scheduler.Step"},
		Cases: []g.Case[string]{{Name: "space", History: " "}, {Name: "tab", History: "\t"}, {Name: "newline", History: "\n"}, {Name: "nonbreaking space", History: "\u00a0"}},
		Driver: func(sep string, r *g.Recorder[int]) error {
			r.Observe("explicit", firstCallback("job", sep))
			r.Observe("implicit", firstCallback("", sep))
			return nil
		},
		Relation: func(_ string, a, b g.Observation[int]) *g.Violation {
			return g.Differs("implicit", "", b.Value, a.Value)
		},
		Calibrations: []g.Calibration[string, int]{{Name: "wrong first callback", Case: "space", Law: "whitespace", Corrupt: func(t g.Trace[int]) g.Trace[int] { t[1].Value = 1; return t }}},
	}
	p.Run(t)
}
