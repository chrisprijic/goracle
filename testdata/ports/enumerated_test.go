package ports

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func Test_B(t *testing.T) {
	goracle.Run(t, goracle.Property[int, []int]{
		ID: "B", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Model:     func(int, goracle.Trace) []int { return []int{1, 2} },
		Driver: func(_ context.Context, _ int, observe goracle.Observe) error {
			observe("a", 1)
			return errors.New("REAL DRIVER ERROR: db closed")
		},
		Check: func(_ int, tr goracle.Trace, _ []int) *goracle.Violation {
			if tr[1].Value == 2 {
				return nil
			}
			return &goracle.Violation{Checkpoint: "b", Difference: "d"}
		},
	})
}

func Test_B2(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "B2", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Model:     func(_ int, tr goracle.Trace) any { return tr[1].Value },
		Driver: func(_ context.Context, _ int, observe goracle.Observe) error {
			observe("a", 1)
			return errors.New("REAL DRIVER ERROR: db closed")
		},
		Check: pass[int, any],
	})
}

func Test_E(t *testing.T) {
	calls := 0
	goracle.Run(t, goracle.Property[int, any]{
		ID: "E", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2, 3}},
		Model:     func(int, goracle.Trace) any { return 0 },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			observe("a", h)
			calls++
			observe("id", calls)
			return nil
		},
		Check: pass[int, any],
	})
}

func Test_H(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "H", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1}, States: []string{"ok"}},
		Model:     func(int, goracle.Trace) any { return 2 },
		Driver: func(_ context.Context, _ int, observe goracle.Observe) error {
			observe("reach", "ok")
			observe("reach", "typo")
			observe("a", 1)
			return nil
		},
		Check: lastEquals[int],
	})
}

func Test_H2(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "H2", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Model:     func(int, goracle.Trace) any { return 1 },
		Driver: func(_ context.Context, _ int, observe goracle.Observe) error {
			observe("reach", "x")
			observe("a", 1)
			return nil
		},
		Check: pass[int, any],
	})
}

func Test_DATA(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "DATA", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2}},
		Model:     func(h int, _ goracle.Trace) any { return h },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			var handle any = time.Unix(0, 0)
			if h == 1 {
				handle = func() int { return h }
			}
			observe("handle", handle)
			observe("a", h)
			return nil
		},
		Check: lastEquals[int],
	})
}

func Test_REJ(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "REJ", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2, 3}},
		Model:     func(int, goracle.Trace) any { return 1 },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			observe("a", h)
			return fmt.Errorf("connection reset after %d", h)
		},
		Check: func(_ int, tr goracle.Trace, expected any) *goracle.Violation {
			if tr[0].Value == 3 {
				return &goracle.Violation{Checkpoint: "b", Law: "l", Difference: "b never came"}
			}
			return goracle.Differs("a", "l", tr[0].Value, expected)
		},
	})
}

func Test_MODEL(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "MODEL", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 1000), Runs: 50, FixedSeeds: seeds(1)},
		Model: func(h int, _ goracle.Trace) any {
			if h >= 500 {
				panic(fmt.Sprintf("model cannot take %d", h))
			}
			return true
		},
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			if h >= 10 && h < 500 {
				return fmt.Errorf("driver cannot take %d", h)
			}
			observe("a", true)
			return nil
		},
		Check: lastEquals[int],
	})
	goracle.Run(t, goracle.ResolvedProperty[int, int, any]{
		ID: "MODEL resolve", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Resolve:   func(int) int { panic("resolve cannot take 1") },
		Model:     func(int, goracle.Trace) any { return true },
		Driver:    observeA[int](true),
		Check:     lastEquals[int],
	})
}

// Test_D never returns: TestUpstream runs it alone under go test -timeout.
func Test_D(t *testing.T) {
	goracle.Run(t, goracle.Property[int, int]{
		ID: "D", Law: law, Owns: owns, Timeout: time.Second,
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(h int, _ goracle.Trace) int { return h },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			observe("a", h)
			select {}
		},
		Check: pass[int, int],
	})
}

func Test_I(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "I", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1, 2}},
		Model:     func(h int, _ goracle.Trace) any { return h },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			if h == 0 {
				h = 9
			}
			observe("a", h)
			return nil
		},
		Check:        lastEquals[int],
		Calibrations: []goracle.Calibration[int]{{Name: "plus one", Law: "l", Fault: goracle.Corrupt(plusOne[int])}},
	})
}

func Test_CAL(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "CAL", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2}},
		Model:     func(h int, _ goracle.Trace) any { return h },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			observe("a", h)
			return nil
		},
		Check: func(_ int, tr goracle.Trace, expected any) *goracle.Violation {
			return goracle.Differs("a", "value", tr[0].Value, expected)
		},
		Calibrations: []goracle.Calibration[int]{
			{Name: "catch", Law: "value", History: goracle.At(0), Fault: goracle.Corrupt(plusOne[int])},
			{Name: "miss", Law: "value", History: goracle.At(0), Fault: goracle.Corrupt(func(tr goracle.Trace, _ int) (goracle.Trace, bool) { return tr, true })},
			{Name: "wrong law", Law: "order", History: goracle.At(1), Fault: goracle.Mutant(func(_ context.Context, h int, observe goracle.Observe) error {
				observe("a", h+1)
				return nil
			})},
			{Name: "wrong difference", Law: "value", Difference: goracle.Contains("too large"), History: goracle.At(0), Fault: goracle.Corrupt(plusOne[int])},
		},
	})
}

// spin waits on a ticker until its context ends: work that never goes quiet.
func spin(ctx context.Context) error {
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

func Test_CLOCK(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "CLOCK", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1, 2, 3, 4}},
		Model:     func(int, goracle.Trace) any { return 1 },
		Driver: func(ctx context.Context, h int, observe goracle.Observe) error {
			return goracle.UseClock(ctx, goracle.ClockOptions{MaxTime: time.Second}, func(ctx context.Context) error {
				if h == 0 {
					time.Sleep(10 * time.Millisecond)
					observe("a", 1)
					return nil
				}
				first := 1
				if h == 2 {
					first = 2
				}
				observe("a", first)
				err := spin(ctx)
				switch h {
				case 3:
					observe("a", 2)
				case 4:
					return errors.New("driver failed after the spin")
				}
				return err
			})
		},
		Check: lastEquals[int],
	})
	orders := []struct {
		choices []uint64
		order   []string
	}{
		{nil, []string{"write 1", "write 2", "read"}},
		{[]uint64{1, 0}, []string{"read", "write 1", "write 2"}},
		{[]uint64{0, 1, 5}, []string{"write 1", "read", "write 2"}},
	}
	goracle.Run(t, goracle.Property[int, []string]{
		ID: "CLOCK schedule", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1, 2}},
		Model:     func(h int, _ goracle.Trace) []string { return orders[h].order },
		Driver: func(ctx context.Context, h int, observe goracle.Observe) error {
			s := goracle.ScheduleFrom(ctx, orders[h].choices)
			value := 0
			s.Schedule(func() { value = 1 }, "write 1", "")
			s.Schedule(func() { value = 2 }, "write 2", "")
			s.Schedule(func() { observe("a", value) }, "read", "")
			s.WaitIdle()
			observe("order", s.Released())
			return nil
		},
		Check: func(_ int, tr goracle.Trace, expected []string) *goracle.Violation {
			if v := goracle.Differs[any]("order", "order", tr[len(tr)-1].Value, expected); v != nil {
				return v
			}
			return goracle.Differs[any]("a", "l", tr[0].Value, 2)
		},
	})
}
