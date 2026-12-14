package goracle

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// ForwardCut finds the first allowed state at or after from, or returns -1.
// Use the previous result as from when observers can skip states but cannot regress.
func ForwardCut[T any](cuts []T, observed T, from int, same func(T, T) bool) int {
	for i := max(from, 0); i < len(cuts); i++ {
		if same(cuts[i], observed) {
			return i
		}
	}
	return -1
}

type task struct {
	queue, label string
	run          func()
}

// Scheduler releases callbacks synchronously in FIFO order within each queue.
// Use it on one goroutine. A callback may schedule more callbacks.
type Scheduler struct {
	choices  []uint
	pending  []task
	released []string
}

// ScheduleFrom selects pending queues by first appearance, modulo the number
// of queues. After the choices run out the oldest pending task always runs.
func ScheduleFrom(choices []uint) *Scheduler {
	return &Scheduler{choices: slices.Clone(choices)}
}

func (s *Scheduler) Schedule(queue, label string, run func()) {
	if queue == "" {
		queue = label
		if end := strings.IndexFunc(label, unicode.IsSpace); end >= 0 {
			queue = label[:end]
		}
	}
	s.pending = append(s.pending, task{queue, label, run})
}

// Step runs one task and reports whether a task was available.
func (s *Scheduler) Step() bool {
	if len(s.pending) == 0 {
		return false
	}
	i := 0
	if len(s.choices) > 0 {
		seen := make(map[string]bool)
		var heads []int
		for j, t := range s.pending {
			if !seen[t.queue] {
				heads = append(heads, j)
				seen[t.queue] = true
			}
		}
		i = heads[s.choices[0]%uint(len(heads))]
		s.choices = s.choices[1:]
	}
	t := s.pending[i]
	s.pending = slices.Delete(s.pending, i, i+1)
	s.released = append(s.released, t.label)
	t.run()
	return true
}

// Drain runs at most limit callbacks and returns an error if work remains.
func (s *Scheduler) Drain(limit int) error {
	for range limit {
		if !s.Step() {
			return nil
		}
	}
	if len(s.pending) > 0 {
		return fmt.Errorf("%d tasks still pending after %d steps", len(s.pending), limit)
	}
	return nil
}

func (s *Scheduler) Released() []string { return slices.Clone(s.released) }

func (s *Scheduler) Count() int { return len(s.pending) }
