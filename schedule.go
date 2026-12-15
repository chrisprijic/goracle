package goracle

import (
	"context"
	"fmt"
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
// already computed, release its delivery: s.Schedule(func() { replies <- r },
// "save a", "").
type Scheduler struct {
	mu sync.Mutex
	// scope is the controlled clock each release settles, nil outside one.
	scope    *scope
	choices  []uint64
	step     int
	pending  []task
	released []string
}

// task is one held callback.
type task struct {
	run          func()
	label, queue string
}

// ScheduleFrom returns a scheduler that releases tasks by a copy of choices.
// When ctx belongs to a running scope, each release settles the bubble.
func ScheduleFrom(ctx context.Context, choices []uint64) *Scheduler {
	s, _ := ctx.Value(scopeKey{}).(*scope)
	return &Scheduler{scope: s, choices: slices.Clone(choices)}
}

// Schedule holds run until the scheduler releases it. An empty label means
// "task N" for the N tasks pending. An empty queue means the label's text
// before its first space.
func (s *Scheduler) Schedule(run func(), label, queue string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if label == "" {
		label = fmt.Sprintf("task %d", len(s.pending))
	}
	if queue == "" {
		queue, _, _ = strings.Cut(label, " ")
	}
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
	if s.step < len(s.choices) {
		var queues []string
		for _, t := range s.pending {
			if !slices.Contains(queues, t.queue) {
				queues = append(queues, t.queue)
			}
		}
		q := queues[s.choices[s.step]%uint64(len(queues))]
		at = slices.IndexFunc(s.pending, func(t task) bool { return t.queue == q })
	}
	s.step++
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
