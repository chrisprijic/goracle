// Package campaigns holds generated properties whose campaigns the runner's
// own tests check in a child go test, under the run seed 20261214.
package campaigns

import (
	"context"
	"iter"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// runSeed is the run seed of every run in want.json.
const runSeed = 20261214

// at is the value that whole draws give at position i of the stream at
// seed, which the runner seeds as rand.NewPCG(seed, i).
func at(seed uint64, i int) uint64 { return rand.New(rand.NewPCG(seed, uint64(i))).Uint64() }

// whole draws a uint64 from the stream, never shrinks, and takes back every
// value but 0.
var whole = gen.Custom(
	func(r *rand.Rand) uint64 { return r.Uint64() },
	func(uint64) iter.Seq[uint64] { return func(func(uint64) bool) {} },
	func(v uint64) bool { return v != 0 })

// below200 owes true and observes whether the history is below 200, after
// entering s.
func below200[H ~int | ~uint64](id string, g goracle.Generated[H]) goracle.Property[H, bool] {
	return goracle.Property[H, bool]{
		ID: id, Law: law, Owns: []string{"x.go"}, Histories: g,
		Model: func(H, goracle.Trace) bool { return true },
		Driver: func(_ context.Context, h H, observe goracle.Observe) error {
			observe("reach", "s")
			observe("a", h < 200)
			return nil
		},
		Check: func(_ H, tr goracle.Trace, expected bool) *goracle.Violation {
			return goracle.Differs("a", "l", tr[len(tr)-1].Value, any(expected))
		},
	}
}

func identity[H any](h H) H { return h }

func TestDefault(t *testing.T) {
	one := below200("one", goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 199), Runs: 5, FixedSeeds: []uint64{1, 2}, Bases: 2, DrawnBases: 1,
		States:      []goracle.State{{Name: "s"}},
		Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: identity[int]}},
		Fixed:       []goracle.FixedHistory[int]{{Name: "f", History: 7, Enters: []string{"s"}}},
	})
	two := below200("two", goracle.Generated[int]{Arbitrary: gen.Integer(0, 199), Runs: 5})
	two.Label = func(int) string { panic("a generated source never calls Label") }
	goracle.Run(t, one, two)
}

func TestDrawnBase(t *testing.T) {
	goracle.Run(t, below200("drawn", goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 255), Runs: 1, FixedSeeds: []uint64{7}, Bases: 1, DrawnBases: 40,
		States:      []goracle.State{{Name: "s"}},
		Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: identity[int]}},
	}))
}

func TestDiscardedBuild(t *testing.T) {
	goracle.Run(t, below200("discarded", goracle.Generated[uint64]{
		Arbitrary: whole, FixedSeeds: []uint64{7}, Bases: 1, DrawnBases: 1,
		Constructed: []goracle.ConstructedHistory[uint64]{{Name: "c", Build: func(h uint64) uint64 {
			if h == at(runSeed, 0) {
				panic("the run seed's first base")
			}
			return h
		}}},
	}))
}

func TestBuildsBeforeChecks(t *testing.T) {
	goracle.Run(t, below200("builds", goracle.Generated[uint64]{
		Arbitrary: whole, Bases: 2,
		Constructed: []goracle.ConstructedHistory[uint64]{{Name: "c", Build: func(h uint64) uint64 {
			switch h {
			case at(runSeed, 0):
				return 0
			case at(runSeed, 1):
				panic("the second build")
			}
			return h
		}}},
	}))
}

func TestBuildTimeout(t *testing.T) {
	p := below200("slow", goracle.Generated[int]{
		Arbitrary: gen.Integer(200, 255), FixedSeeds: []uint64{1}, Bases: 1,
		Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Build: func(h int) int {
			time.Sleep(150 * time.Millisecond)
			return h
		}}},
	})
	p.Timeout = 50 * time.Millisecond
	goracle.Run(t, p)
}

func TestDrawPanics(t *testing.T) {
	goracle.Run(t, below200("draws", goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { panic("no draw") },
			func(int) iter.Seq[int] { return func(func(int) bool) {} },
			func(int) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	}))
}

func TestTakeBackPanics(t *testing.T) {
	goracle.Run(t, below200("takes", goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { return 1 },
			func(int) iter.Seq[int] { return func(func(int) bool) {} },
			func(int) bool { panic("no take back") }),
		Fixed: []goracle.FixedHistory[int]{{Name: "f", History: 1}},
	}))
}

func TestMapWithFixed(t *testing.T) {
	goracle.Run(t, below200("mapped", goracle.Generated[int]{
		Arbitrary: gen.Map(gen.Integer(0, 99), func(h int) int { return h * 2 }),
		Fixed:     []goracle.FixedHistory[int]{{Name: "f", History: 4}},
	}))
}

func TestPathReplay(t *testing.T) {
	goracle.Run(t, below200("g", goracle.Generated[int]{Arbitrary: gen.Integer(0, 255), Runs: 20, FixedSeeds: []uint64{1}}))
}

func TestCheckTimeout(t *testing.T) {
	p := below200("late", goracle.Generated[int]{Arbitrary: gen.Integer(200, 255), Runs: 1, FixedSeeds: []uint64{1}})
	check := p.Check
	p.Check = func(h int, tr goracle.Trace, expected bool) *goracle.Violation {
		time.Sleep(100 * time.Millisecond)
		return check(h, tr, expected)
	}
	p.Timeout = 50 * time.Millisecond
	goracle.Run(t, p)
}

// link nests two levels of data per node.
type link struct{ Next *link }

func TestDeepDraw(t *testing.T) {
	var deep *link
	for range 10000 {
		deep = &link{deep}
	}
	goracle.Run(t, goracle.Property[*link, bool]{
		ID: "deep", Law: law, Owns: []string{"x.go"},
		Histories: goracle.Generated[*link]{
			Arbitrary: gen.Custom(
				func(*rand.Rand) *link { return deep },
				func(*link) iter.Seq[*link] { return func(func(*link) bool) {} },
				func(*link) bool { return true }),
			Runs: 1, FixedSeeds: []uint64{1},
		},
		Model:  func(*link, goracle.Trace) bool { return true },
		Driver: func(context.Context, *link, goracle.Observe) error { panic("the driver ran") },
		Check:  func(*link, goracle.Trace, bool) *goracle.Violation { return nil },
	})
}

func TestSlashID(t *testing.T) {
	goracle.Run(t, below200("team/spending", goracle.Generated[int]{Arbitrary: gen.Integer(200, 255), Runs: 1, FixedSeeds: []uint64{1}}))
}
