package meter

import (
	"testing"
	"time"
)

// The cut runs the BeforeCut function once, outside the lock so that it
// may reach a site, which deadlocked before. A driver that recovers the cut
// panics again at its next tick, and the window still ends cut.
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
		if c := <-cuts; c.Work != 2 || !c.Cut || len(cuts) != 0 {
			t.Errorf("BeforeCut saw %+v, and ran %d more times", c, len(cuts))
		}
		if s.Work != 3 || !s.Cut {
			t.Errorf("the window ended with %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cut deadlocked")
	}
}
