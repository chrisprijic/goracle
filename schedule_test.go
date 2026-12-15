package goracle_test

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// Each release counts the queues of the tasks pending at that moment, in
// the order they were scheduled. An empty queue is the label's first word
// and an empty label is "task N". A release with nothing pending consumes
// no choice, and once the choices run out the oldest task goes first.
func TestSchedulerReleasesByChoice(t *testing.T) {
	choices := []uint64{0, 0, 0, math.MaxUint64}
	s := goracle.ScheduleFrom(context.Background(), choices)
	choices[3] = 0
	for _, l := range []string{"A 1", "B 1"} {
		s.Schedule(func() {}, l, "")
	}
	s.Schedule(func() {}, "late", "A")
	for s.WaitOne() {
	}
	s.Schedule(func() {}, "", "")
	s.Schedule(func() {}, "D 1", "")
	s.WaitIdle()
	want := []string{"A 1", "B 1", "late", "D 1", "task 0"}
	if got := s.Released(); !slices.Equal(got, want) {
		t.Fatalf("released %v, want %v", got, want)
	}
}

// Inside a scope a release settles the bubble, so a task that the released
// callback's goroutine schedules is pending when WaitOne returns, and
// WaitIdle settles before it looks. Many goroutines may schedule at once.
func TestSchedulerSettlesTheClock(t *testing.T) {
	err := goracle.ClockTest(t, goracle.ClockOptions{}, func(ctx context.Context) error {
		s := goracle.ScheduleFrom(ctx, nil)
		var producers sync.WaitGroup
		for range 8 {
			producers.Go(func() { s.Schedule(func() {}, "early", "") })
		}
		producers.Wait()
		s.Schedule(func() { go s.Schedule(func() {}, "follow up", "") }, "first", "")
		for range 9 {
			s.WaitOne()
		}
		if !s.WaitOne() {
			t.Error("the follow up was not pending after its parent's release")
		}
		go s.Schedule(func() {}, "producer", "")
		s.WaitIdle()
		if got := s.Released(); len(got) != 11 || got[9] != "follow up" || got[10] != "producer" {
			t.Errorf("released %v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Settled and two schedulers wait from three goroutines while the watchdog
// settles at the budget. Go panics when two goroutines of a bubble wait at
// once, and the scope's wait lock serializes them. Run with -race.
func TestClockWaitersShareOneLock(t *testing.T) {
	for range 200 {
		err := goracle.ClockTest(t, goracle.ClockOptions{MaxTime: 10 * time.Millisecond}, func(ctx context.Context) error {
			var wg sync.WaitGroup
			for g := range 2 {
				wg.Go(func() {
					s := goracle.ScheduleFrom(ctx, []uint64{1, 0, 1})
					for i := range 20 {
						s.Schedule(func() { time.Sleep(time.Millisecond) }, fmt.Sprintf("q%d %d", i%3, g), "")
						if i%5 == 0 {
							s.WaitIdle()
						}
					}
					s.WaitIdle()
				})
			}
			wg.Go(func() {
				for range 20 {
					goracle.Settled(ctx, ctx.Done())
					time.Sleep(time.Millisecond)
				}
			})
			wg.Wait()
			return nil
		})
		if _, overran := err.(*goracle.ClockError); err != nil && !overran {
			t.Fatal(err)
		}
	}
}
