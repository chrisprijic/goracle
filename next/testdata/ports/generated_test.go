package ports

import (
	"testing"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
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
