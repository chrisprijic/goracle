package ports

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
	"github.com/chrisprijic/goracle/probe"
)

// wide is a property over integers 0 to 1,000,000 whose model owes true
// where owed holds, and whose driver observes true.
func wide(id string, fixedSeeds []uint64, owed func(int) bool) goracle.Property[int, any] {
	return goracle.Property[int, any]{
		ID: id, Law: law, Owns: owns,
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 1_000_000), Runs: 100, FixedSeeds: fixedSeeds},
		Model:     func(h int, _ goracle.Trace) any { return owed(h) },
		Driver:    observeA[int](true),
		Check:     lastEquals[int],
	}
}

func Test_C0(t *testing.T) {
	zeroOnly := func(h int) bool { return h > 0 }
	goracle.Run(t, wide("C0", seeds(10), zeroOnly), wide("C0 share", seeds(1000), zeroOnly))
}

func Test_C(t *testing.T) {
	maximumOnly := func(h int) bool { return h < 1_000_000 }
	goracle.Run(t, wide("C", seeds(10), maximumOnly), wide("C share", seeds(1000), maximumOnly))
}

func Test_FIX(t *testing.T) {
	p := wide("FIX", seeds(1), func(h int) bool { return h != 777_777 })
	p.Histories = goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 1_000_000), Runs: 100, FixedSeeds: seeds(1),
		Fixed: []goracle.FixedHistory[int]{{Name: "regression", History: 777_777}},
	}
	goracle.Run(t, p)
}

func Test_R(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "R", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 99), Runs: 20, FixedSeeds: seeds(1), Bases: 1,
			States:      []goracle.State{{Name: "s"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: func(h int) int { return h }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "f", History: 5, Enters: []string{"s"}}},
		},
		Model:  func(int, goracle.Trace) any { return 0 },
		Driver: observeA[int](0),
		Check:  pass[int, any],
	}, goracle.Property[int, any]{
		ID: "R enumerated", Law: law, Owns: owns,
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2}, States: []string{"s"}},
		Model:     func(int, goracle.Trace) any { return 0 },
		Driver:    observeA[int](0),
		Check:     pass[int, any],
	})
}

func Test_PRIM(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "PRIM", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 99), Runs: 20, FixedSeeds: seeds(3), Bases: 5,
			States:      []goracle.State{{Name: "s"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: func(h int) int { return h % 2 * 40 }}},
		},
		Model:  func(int, goracle.Trace) any { return 0 },
		Driver: observeA[int](0),
		Check:  pass[int, any],
	})
}

func Test_M(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "M", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 59_999), Runs: 50, FixedSeeds: seeds(3)},
		Model:     func(int, goracle.Trace) any { return true },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			observe("a", h < 300)
			return nil
		},
		Check: lastEquals[int],
	})
}

func Test_A(t *testing.T) {
	goracle.Run(t, goracle.Property[[]int, any]{
		ID: "A", Law: law, Owns: owns,
		Histories: goracle.Generated[[]int]{Arbitrary: gen.Slice(gen.Integer(0, 999), 5, 24), Runs: 50},
		Model:     func([]int, goracle.Trace) any { return []int{} },
		Driver: func(_ context.Context, h []int, _ goracle.Observe) error {
			for _, x := range h {
				if x >= 10 {
					return fmt.Errorf("index out of range [%d] with length 3", x)
				}
			}
			return nil
		},
		Check: pass[[]int, any],
	})
}

func Test_K(t *testing.T) {
	goracle.Run(t, goracle.Property[[]int, any]{
		ID: "K", Law: law, Owns: owns,
		Histories: goracle.Generated[[]int]{Arbitrary: gen.Slice(gen.Integer(0, 199), 1, 20), Runs: 50, FixedSeeds: seeds(6)},
		Model:     func([]int, goracle.Trace) any { return true },
		Driver: func(_ context.Context, h []int, observe goracle.Observe) error {
			for i, x := range h {
				observe(fmt.Sprintf("step %d", i), x < 100)
			}
			return nil
		},
		Check: func(_ []int, tr goracle.Trace, expected any) *goracle.Violation {
			for _, o := range tr {
				if v := goracle.Differs(o.Checkpoint, "l", o.Value, expected); v != nil {
					return v
				}
			}
			return nil
		},
	})
}

func Test_LAWS(t *testing.T) {
	goracle.Run(t, goracle.Property[[]int, any]{
		ID: "LAWS", Law: law, Owns: owns,
		Histories: goracle.Generated[[]int]{
			Arbitrary: gen.Slice(gen.Integer(0, 999), 0, 6), Runs: 50, FixedSeeds: seeds(1), Bases: 1,
			Constructed: []goracle.ConstructedHistory[[]int]{{Name: "big first", Enters: []string{}, Build: func([]int) []int { return []int{950, 3, 1} }}},
		},
		Model:  func([]int, goracle.Trace) any { return nil },
		Driver: func(_ context.Context, h []int, observe goracle.Observe) error { observe("list", h); return nil },
		Check: func(_ []int, tr goracle.Trace, _ any) *goracle.Violation {
			xs := tr[0].Value.([]int)
			if slices.ContainsFunc(xs, func(x int) bool { return x >= 900 }) {
				return &goracle.Violation{Checkpoint: "list", Law: "small", Difference: "an element is 900 or more"}
			}
			if !slices.IsSorted(xs) {
				return &goracle.Violation{Checkpoint: "list", Law: "sorted", Difference: "out of order"}
			}
			return nil
		},
	})
}

func Test_STRAY(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "STRAY", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 999), Runs: 50, FixedSeeds: seeds(1), Bases: 1,
			States:      []goracle.State{{Name: "s"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: func(int) int { return 777 }}},
		},
		Model: func(int, goracle.Trace) any { return true },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			state := "s"
			if h == 0 {
				state = "stray"
			}
			observe("reach", state)
			observe("a", h != 777)
			return nil
		},
		Check: lastEquals[int],
	})
}

func Test_BUILT(t *testing.T) {
	const mark = 424_242
	goracle.Run(t, goracle.Property[[]int, any]{
		ID: "BUILT", Law: law, Owns: owns,
		Histories: goracle.Generated[[]int]{
			Arbitrary: gen.Slice(gen.Integer(0, 999_999), 0, 8), Runs: 20, FixedSeeds: seeds(1), Bases: 1,
			Constructed: []goracle.ConstructedHistory[[]int]{{Name: "marked", Enters: []string{}, Build: func(base []int) []int {
				return append(append([]int{mark}, base[:min(6, len(base))]...), 1)
			}}},
		},
		Model: func([]int, goracle.Trace) any { return true },
		Driver: func(_ context.Context, h []int, observe goracle.Observe) error {
			observe("a", len(h) == 0 || h[0] != mark)
			return nil
		},
		Check: lastEquals[[]int],
	})
}

// Test_dr's driver prints a line on each call, which the replays count.
func Test_dr(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "dr", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 255), Runs: 1, FixedSeeds: seeds(1), Bases: 1, DrawnBases: 40,
			States:      []goracle.State{{Name: "s"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: func(h int) int { return h }}},
		},
		Model: func(int, goracle.Trace) any { return true },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			fmt.Println("driver called")
			observe("reach", "s")
			observe("a", h < 200)
			return nil
		},
		Check: lastEquals[int],
	})
}

func Test_PROBE(t *testing.T) {
	goracle.Run(t, goracle.Property[int, any]{
		ID: "PROBE", Law: law, Owns: owns,
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 99), Runs: 100, FixedSeeds: seeds(1), Bases: 1,
			States:      []goracle.State{{Name: "s", Probe: "shop#discount", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("low")}}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "in", Enters: []string{"s"}, Build: func(int) int { return 80 }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "low", History: 10}},
		},
		Predict: func(h int) map[string]bool { return map[string]bool{"s": h >= 50} },
		Model:   func(h int, _ goracle.Trace) any { return h },
		Driver: func(ctx context.Context, h int, observe goracle.Observe) error {
			probe.Report(ctx, "shop#discount", h >= 60)
			observe("a", h)
			return nil
		},
		Check: lastEquals[int],
	})
}
