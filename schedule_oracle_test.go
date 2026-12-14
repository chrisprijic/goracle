// Compare callback order and work left after one bounded drain.
//
//	s := goracle.ScheduleFrom([]uint{2})
//	s.Schedule("a", "a 0", first)
//	s.Schedule("b", "b 1", second)
//	s.Drain(1) // → first runs, one pending, error
//
// Each queue holds enqueue ordinals. The oldest remaining ordinal in each
// queue decides its current rank. A child is younger than all initial work.
// Only simple space-delimited labels participate in the FIFO model.
package goracle_test

import (
	"fmt"
	"slices"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type scheduleHistory struct {
	Queues   string
	Choices  []uint
	Limit    int
	Implicit bool
	Child    string
}

type queueResult struct {
	Calls, Released []string
	Pending         int
	Error, Panic    bool
}

func runSchedule(h scheduleHistory) (v queueResult) {
	defer func() {
		if recover() != nil {
			v.Panic = true
		}
	}()
	s := g.ScheduleFrom(h.Choices)
	for i, q := range h.Queues {
		label := fmt.Sprintf("%c %d", q, i)
		queue := string(q)
		if h.Implicit {
			queue = ""
		}
		s.Schedule(queue, label, func() {
			v.Calls = append(v.Calls, label)
			if i == 0 && h.Child != "" {
				s.Schedule(h.Child, "child", func() { v.Calls = append(v.Calls, "child") })
			}
		})
	}
	v.Error = s.Drain(h.Limit) != nil
	v.Pending = s.Count()
	v.Released = append([]string(nil), s.Released()...)
	return v
}

func predictSchedule(h scheduleHistory) g.Trace[queueResult] {
	var queues [3][]int
	names := h.Queues + h.Child
	for i, q := range h.Queues {
		queues[q-'a'] = append(queues[q-'a'], i)
	}
	var v queueResult
	for step := range h.Limit {
		var heads []int
		for _, fifo := range queues {
			if len(fifo) > 0 {
				heads = append(heads, fifo[0])
			}
		}
		if len(heads) == 0 {
			break
		}
		slices.Sort(heads)
		rank := 0
		if step < len(h.Choices) {
			rank = int(h.Choices[step]) % len(heads)
		}
		id := heads[rank]
		q := names[id] - 'a'
		queues[q] = queues[q][1:]
		label := "child"
		if id < len(h.Queues) {
			label = fmt.Sprintf("%c %d", names[id], id)
		}
		v.Calls = append(v.Calls, label)
		if id == 0 && h.Child != "" {
			child := h.Child[0] - 'a'
			queues[child] = append(queues[child], len(h.Queues))
		}
	}
	v.Released = v.Calls
	for _, fifo := range queues {
		v.Pending += len(fifo)
	}
	v.Error = v.Pending != 0
	return g.Trace[queueResult]{{Checkpoint: "drain", Value: v}}
}

func TestQueueModel(t *testing.T) {
	p := g.Property[scheduleHistory, queueResult]{
		ID: "queue-model", Law: g.Law{
			Name:      "bounded FIFO",
			Statement: "Drain releases pending queue heads by choice modulo queue count, oldest first after exhaustion, within budget. It reports remaining work.",
			Authority: "schedule.go Scheduler, ScheduleFrom and Drain. docs/reference.md Logical time.",
			Limits:    "Up to eight initial tasks on a, b, c, one optional child, one nonnegative drain, space-delimited labels. Error text ignored.",
		},
		Owns: []string{"schedule.go#ScheduleFrom", "schedule.go#Scheduler.Schedule", "schedule.go#Scheduler.Drain", "schedule.go#Scheduler.Count", "schedule.go#Scheduler.Released"},
		Cases: []g.Case[scheduleHistory]{
			{Name: "wrap", History: scheduleHistory{"ab", []uint{2}, 2, false, ""}},
			{Name: "choose first", History: scheduleHistory{"ab", []uint{0}, 2, false, ""}},
			{Name: "third queue", History: scheduleHistory{"abc", []uint{2}, 1, false, ""}},
			{Name: "new heads", History: scheduleHistory{"aba", []uint{0, 1}, 3, false, ""}},
			{Name: "oldest", History: scheduleHistory{"aa", nil, 2, false, ""}},
			{Name: "zero budget", History: scheduleHistory{"a", nil, 0, false, ""}},
			{Name: "same word", History: scheduleHistory{"aa", []uint{1}, 1, true, ""}},
			{Name: "spawn", History: scheduleHistory{"ab", []uint{0, 1}, 2, false, "c"}},
			{Name: "empty", History: scheduleHistory{"", nil, 1, false, ""}},
		},
		Seeds: []uint64{17}, Runs: 100,
		Generate: func(t *g.Tape) scheduleHistory {
			h := scheduleHistory{Limit: t.Intn(10), Implicit: t.Intn(2) == 1}
			for range t.Intn(9) {
				h.Queues += string("abc"[t.Intn(3)])
			}
			for range t.Intn(9) {
				h.Choices = append(h.Choices, uint(t.Intn(12)))
			}
			if len(h.Queues) > 0 && t.Intn(2) == 1 {
				h.Child = string("abc"[t.Intn(3)])
			}
			return h
		},
	}
	p.Model = predictSchedule
	p.Driver = func(h scheduleHistory, r *g.Recorder[queueResult]) error {
		r.Observe("drain", runSchedule(h))
		return nil
	}
	p.Calibrations = []g.Calibration[scheduleHistory, queueResult]{
		{Name: "reverse callbacks", Case: "wrap", Law: p.Law.Name, Corrupt: func(t g.Trace[queueResult]) g.Trace[queueResult] { slices.Reverse(t[0].Value.Calls); return t }},
		{Name: "hide pending error", Case: "zero budget", Law: p.Law.Name, Corrupt: func(t g.Trace[queueResult]) g.Trace[queueResult] { t[0].Value.Error = false; return t }},
	}
	p.Run(t)
}

func TestStepResult(t *testing.T) {
	p := g.Property[int, bool]{
		ID: "step-result",
		Law: g.Law{
			Name:      "availability",
			Statement: "Step reports whether a callback was available.",
			Authority: "Scheduler.Step",
			Limits:    "Zero or one initial task, no children.",
		},
		Owns:  []string{"schedule.go#Scheduler.Step", "schedule.go#ScheduleFrom", "schedule.go#Scheduler.Schedule"},
		Cases: []g.Case[int]{{Name: "empty"}, {Name: "one", History: 1}},
		Model: func(n int) g.Trace[bool] {
			return g.Trace[bool]{{Checkpoint: "first", Value: n == 1}, {Checkpoint: "second", Value: false}}
		},
		Driver: func(n int, r *g.Recorder[bool]) error {
			defer func() {
				if recover() != nil {
					r.Observe("panic", false)
				}
			}()
			s := g.ScheduleFrom(nil)
			for range n {
				s.Schedule("a", "one", func() {})
			}
			r.Observe("first", s.Step())
			r.Observe("second", s.Step())
			return nil
		},
		Calibrations: []g.Calibration[int, bool]{{Name: "phantom callback", Case: "empty", Law: "availability", Corrupt: func(t g.Trace[bool]) g.Trace[bool] { t[0].Value = true; return t }}},
	}
	p.Run(t)
}
