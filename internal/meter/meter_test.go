package meter

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// The cut runs the BeforeCut function once, outside the lock so that it
// may record a hit, which deadlocked before. A driver that recovers the
// cut panics again at its next tick, which the window still counts, as it
// counts the hit.
func TestCutIsLatched(t *testing.T) {
	cuts, ended := make(chan Stats, 2), make(chan Stats)
	go func() {
		Begin(1, func(s Stats) {
			Hit("in cut", false, 0, nil)
			cuts <- s
		})
		defer Release()
		tick := func() (cut bool) {
			defer func() { _, cut = recover().(BudgetExceeded) }()
			Tick(false)
			return false
		}
		if tick() || !tick() || !tick() {
			t.Error("the second and third ticks do not both cut")
		}
		ended <- End()
	}()
	select {
	case s := <-ended:
		if c := <-cuts; c.Work != 2 || len(cuts) != 0 {
			t.Errorf("BeforeCut saw %+v, and ran %d more times", c, len(cuts))
		}
		if s.Work != 4 {
			t.Errorf("the window ended with %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cut deadlocked")
	}
}

// A site evaluation is work, so hits can pass the limit between ticks. A
// window that ends with no tick after them was never cut, and the next
// tick cuts once.
func TestHitsAreWork(t *testing.T) {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for ticks := range 2 {
			cuts, cut := 0, false
			Begin(2, func(Stats) { cuts++ })
			for range 3 {
				Hit("x", false, 0, nil)
			}
			if ticks == 1 {
				func() {
					defer func() { _, cut = recover().(BudgetExceeded) }()
					Tick(false)
				}()
			}
			s := End()
			Release()
			if cut != (ticks == 1) || cuts != ticks || s.Work != uint64(3+ticks) {
				t.Errorf("%d ticks: cut %v, %d cuts, %+v", ticks, cut, cuts, s)
			}
		}
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("hits past the limit deadlocked the window")
	}
}

// A second goroutine past the limit waits for the first to save the cut,
// since its panic may end the process before the cut is saved.
func TestTicksWaitForTheCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saving, saved := make(chan struct{}), make(chan struct{})
		Begin(1, func(Stats) {
			close(saving)
			<-saved
		})
		defer Release()
		Tick(false)
		tick := func(cut chan<- any) {
			defer func() { cut <- recover() }()
			Tick(false)
		}
		first, second := make(chan any, 1), make(chan any, 1)
		go tick(first)
		<-saving
		go tick(second)
		synctest.Wait()
		if len(second) > 0 {
			t.Error("a tick panicked while the cut was being saved")
		}
		close(saved)
		for _, cut := range []chan any{first, second} {
			if v, ok := (<-cut).(BudgetExceeded); !ok {
				t.Errorf("a tick past the limit ended with %v", v)
			}
		}
	})
}

// A worker that a WaitGroup joined is still counted for a moment after,
// which marks no window Clocked. A goroutine that outlives its window may
// tick in any later one, so it marks that window and every later one,
// their cuts included, Clocked.
func TestLeakClocksLaterWindows(t *testing.T) {
	for range 1000 {
		Begin(0, nil)
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() { Tick(false) })
		}
		wg.Wait()
		s := End()
		Release()
		if s.Clocked || s.Work != 32 {
			t.Fatalf("a window with joined workers ended with %+v", s)
		}
	}
	stop := make(chan struct{})
	defer func() {
		close(stop)
		leaked = false
	}()
	Begin(0, nil)
	go func() { <-stop }()
	leak := End()
	Release()
	var cut Stats
	Begin(1, func(s Stats) { cut = s })
	func() {
		defer func() { recover() }()
		Tick(false)
		Tick(false)
	}()
	next := End()
	Release()
	if !leak.Clocked || !cut.Clocked || !next.Clocked {
		t.Errorf("the leak's window, a later cut and the later window are clocked %t, %t and %t", leak.Clocked, cut.Clocked, next.Clocked)
	}
}
