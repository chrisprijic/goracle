package site

import (
	"testing"
	"time"
)

// A reached arithmetic swap records an infection where it changes the value,
// as upstream's m(id) does (mutation-switch.cjs).
func TestArithmeticInfects(t *testing.T) {
	Begin(0)
	Arithmetic("changes", true, 1, 2)
	Arithmetic("same", true, 1, 0)
	n := 1
	Step("step", true, &n)
	s := End()
	if !s.Infected["changes"] || s.Infected["same"] || !s.Infected["step"] || !s.Hits["same"] {
		t.Fatalf("%+v", s)
	}
}

// End without Begin says so, where it dereferenced nil before.
func TestEndWithoutBegin(t *testing.T) {
	defer func() {
		if v := recover(); v != "goracle gaps: site.End without site.Begin" {
			t.Fatalf("recovered %v", v)
		}
	}()
	End()
}

// The function that BeforeCut registers runs outside the lock, so it may
// reach a site. It deadlocked before. The test waits for the unit to end,
// so the next test can begin one.
func TestCutOutsideLock(t *testing.T) {
	done, ended := make(chan uint64, 1), make(chan struct{})
	go func() {
		defer close(ended)
		Begin(1)
		defer End()
		BeforeCut(func(s Stats) {
			Active("in cut")
			done <- s.Work
		})
		defer func() {
			if _, ok := recover().(BudgetExceeded); !ok {
				t.Error("no cut")
			}
		}()
		Tick(false)
		Tick(false)
	}()
	select {
	case work := <-done:
		<-ended
		if work != 2 {
			t.Fatalf("cut at work %d", work)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cut deadlocked")
	}
}

// A unit keeps the first operands each comparison saw, as upstream keeps
// each test's first pair (capture-setup.mjs line 809).
func TestFirstOperands(t *testing.T) {
	Begin(0)
	Order("o", "<", 1, 2)
	Order("o", "<", 3, 3)
	s := End()
	if len(s.Operands["o"]) != 1 || s.Operands["o"][0] != "1, 2" || !s.Infected["o"] {
		t.Fatalf("%+v", s)
	}
}
