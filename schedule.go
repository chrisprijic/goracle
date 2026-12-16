package goracle

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Scheduler releases held callbacks in an order taken from a list of
// numbers, upstream's DataScheduler. A history that holds the numbers
// replays exactly, shrinks like any slice, and prints as data.
//
// A task belongs to a queue, and each queue releases its tasks in the order
// they were scheduled. At each release the scheduler takes the next choice c
// and releases the oldest task of queue c % n, counting the n queues of the
// tasks pending at that release in the order they were scheduled. Once the
// choices run out it releases the oldest task overall. Tasks are never
// sorted.
//
// Schedule is safe from any goroutine. Two goroutines that schedule in the
// same settled window are not ordered by Go, so a deterministic history
// schedules from one goroutine at a time. A panic in a released callback
// reaches the WaitOne caller as a driver failure. To hold a result that is
// already computed, release its delivery: s.Schedule("save a", func() {
// replies <- r }).
type Scheduler struct {
	mu sync.Mutex
	// scope is the controlled clock each release settles, nil outside one.
	scope    *scope
	choices  []uint64
	pending  []task
	released []string
}

// task is one held callback.
type task struct {
	run          func()
	label, queue string
}

// ScheduleFrom returns a scheduler that releases tasks by a copy of choices.
// When ctx is the context UseClock or ClockTest passed to f, each release
// settles the bubble. Given the driver's context while UseClock runs, it
// panics, since that context reaches no bubble. A plain test's own context
// inside ClockTest carries nothing that tells it from no clock, so a
// scheduler made from it never settles.
func ScheduleFrom(ctx context.Context, choices []uint64) *Scheduler {
	return &Scheduler{scope: scopeOf(ctx, "ScheduleFrom"), choices: slices.Clone(choices)}
}

// Schedule holds run until the scheduler releases it, in the queue that
// label's text before its first space names.
func (s *Scheduler) Schedule(label string, run func()) {
	queue, _, _ := strings.Cut(label, " ")
	s.ScheduleQueue(label, queue, run)
}

// ScheduleQueue holds run in queue until the scheduler releases it.
func (s *Scheduler) ScheduleQueue(label, queue string, run func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = append(s.pending, task{run, label, queue})
}

// WaitOne releases one pending task and runs it on the caller's goroutine
// without holding the scheduler's lock, then, inside a scope, waits for the
// bubble to settle as Settled does. With nothing pending it returns false
// and consumes no choice. Inside a scope only a goroutine of its bubble may
// call it.
func (s *Scheduler) WaitOne() bool {
	s.mu.Lock()
	if len(s.pending) == 0 {
		s.mu.Unlock()
		return false
	}
	at := 0
	if len(s.choices) > 0 {
		seen := make(map[string]bool)
		var heads []int
		for i, t := range s.pending {
			if !seen[t.queue] {
				seen[t.queue] = true
				heads = append(heads, i)
			}
		}
		at = heads[s.choices[0]%uint64(len(heads))]
		s.choices = s.choices[1:]
	}
	t := s.pending[at]
	s.pending = slices.Delete(s.pending, at, at+1)
	s.released = append(s.released, t.label)
	s.mu.Unlock()
	t.run()
	s.settle()
	return true
}

// WaitIdle settles the bubble inside a scope, then releases tasks until none
// is pending, including tasks that released tasks schedule. A producer that
// always schedules another task makes WaitIdle loop forever. Bound WaitOne
// instead. Inside a scope only a goroutine of its bubble may call it.
func (s *Scheduler) WaitIdle() {
	s.settle()
	for s.WaitOne() {
	}
}

// settle waits for the bubble to settle when the scheduler has a scope.
func (s *Scheduler) settle() {
	if s.scope != nil {
		s.scope.settle()
	}
}

// Released returns a copy of the released tasks' labels, in release order.
func (s *Scheduler) Released() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.released)
}
