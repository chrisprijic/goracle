// Package calibrations holds properties whose calibration units the
// runner's own tests check in a child go test.
package calibrations

import (
	"context"
	"iter"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/probe"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// last owes law l at checkpoint a: the last observation equals the
// history.
func last(h int, tr goracle.Trace, _ any) *goracle.Violation {
	var got any
	if len(tr) > 0 {
		got = tr[len(tr)-1].Value
	}
	return goracle.Differs[any]("a", "l", got, h)
}

// observing observes the history plus add at checkpoint a, after it marks
// state big for a history of 100 or more.
func observing(add int) goracle.Driver[int] {
	return func(_ context.Context, h int, observe goracle.Observe) error {
		if h >= 100 {
			observe("reach", "big")
		}
		observe("a", h+add)
		return nil
	}
}

// plusOne adds one to every observation at checkpoint a.
func plusOne(tr goracle.Trace, _ int) (goracle.Trace, bool) {
	for i, o := range tr {
		if o.Checkpoint == "a" {
			tr[i].Value = o.Value.(int) + 1
		}
	}
	return tr, true
}

// generated is a property over 0 to 199 whose construction c builds 100 to
// 199 from its base, so it enters big.
func generated(id string, calibrations ...goracle.Calibration[int]) goracle.Property[int, any] {
	return goracle.Property[int, any]{
		ID: id, Law: law, Owns: []string{"x.go"},
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 199), Runs: 1, FixedSeeds: []uint64{1}, Bases: 1,
			States:      []goracle.State{{Name: "big"}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"big"}, Build: func(h int) int { return h%100 + 100 }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "low", History: 1}, {Name: "claims big", History: 2, Enters: []string{"big"}}},
		},
		Model:        func(int, goracle.Trace) any { return nil },
		Driver:       observing(0),
		Check:        last,
		Calibrations: calibrations,
	}
}

func TestBound(t *testing.T) {
	goracle.Run(t, generated("bound",
		goracle.Calibration[int]{Name: "on fixed", Law: "l", History: goracle.Fixed("low"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "on built", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Mutant(observing(1))},
		goracle.Calibration[int]{Name: "unentered", Law: "l", History: goracle.Fixed("claims big"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "no change", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Corrupt(func(tr goracle.Trace, h int) (goracle.Trace, bool) {
			return tr, h < 0
		})},
	))
}

// TestSelectors registers nothing: each declaration has one bad selector.
func TestSelectors(t *testing.T) {
	cases := goracle.Property[int, any]{
		ID: "cases", Law: law, Owns: []string{"x.go"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Model:     func(int, goracle.Trace) any { return nil },
		Driver:    observing(0),
		Check:     last,
		Calibrations: []goracle.Calibration[int]{
			{Name: "built", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Corrupt(plusOne)},
		},
	}
	outside := cases
	outside.ID = "outside"
	outside.Calibrations = []goracle.Calibration[int]{{Name: "far", Law: "l", History: goracle.At(1), Fault: goracle.Corrupt(plusOne)}}
	goracle.Run(t, cases, outside,
		generated("kind", goracle.Calibration[int]{Name: "first", Law: "l", History: goracle.At(0), Fault: goracle.Corrupt(plusOne)}),
		generated("absent", goracle.Calibration[int]{Name: "gone", Law: "l", History: goracle.Fixed("nope"), Fault: goracle.Corrupt(plusOne)}),
		generated("empty", goracle.Calibration[int]{Name: "any", Law: "l", History: goracle.Fixed("low"), Difference: goracle.Literal(""), Fault: goracle.Corrupt(plusOne)}),
	)
}

// enumerated is a property over cases whose driver observes 9 for case 0,
// which breaks law l, and the case itself for any other.
func enumerated(id string, calibrations ...goracle.Calibration[int]) goracle.Property[int, any] {
	return goracle.Property[int, any]{
		ID: id, Law: law, Owns: []string{"x.go"},
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1, 2}},
		Model:     func(int, goracle.Trace) any { return nil },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			if h == 0 {
				h = 9
			}
			observe("a", h)
			return nil
		},
		Check:        last,
		Calibrations: calibrations,
	}
}

// TestFirstQualified searches the cases. Case 0 breaks the law, so case 1
// is the first that qualifies, and its corruption, which the check
// passes, decides before case 2's would be rejected.
func TestFirstQualified(t *testing.T) {
	goracle.Run(t, enumerated("first", goracle.Calibration[int]{Name: "c", Law: "l", Fault: goracle.Corrupt(func(tr goracle.Trace, h int) (goracle.Trace, bool) {
		if h == 1 {
			return tr, true
		}
		return plusOne(tr, h)
	})}))
}

// TestUnqualifiedNotData corrupts case 0, which does not qualify, into a
// value that is not data. The search moves on to case 1.
func TestUnqualifiedNotData(t *testing.T) {
	goracle.Run(t, enumerated("not data", goracle.Calibration[int]{Name: "c", Law: "l", Fault: goracle.Corrupt(func(tr goracle.Trace, h int) (goracle.Trace, bool) {
		if h == 0 {
			return goracle.Trace{{Checkpoint: "a", Value: make(chan int)}}, true
		}
		return plusOne(tr, h)
	})}))
}

// TestFixedQualified searches a generated source where only fixed history
// f passes clean: the driver observes any other history wrong.
func TestFixedQualified(t *testing.T) {
	p := generated("fixed", goracle.Calibration[int]{Name: "c", Law: "l", Fault: goracle.Corrupt(func(tr goracle.Trace, _ int) (goracle.Trace, bool) {
		return tr, true
	})})
	p.Histories = goracle.Generated[int]{Arbitrary: gen.Integer(0, 199), Runs: 1, Fixed: []goracle.FixedHistory[int]{{Name: "f", History: 7}}}
	p.Driver = func(_ context.Context, h int, observe goracle.Observe) error {
		if h != 7 {
			h = -1
		}
		observe("a", h)
		return nil
	}
	goracle.Run(t, p)
}

// whole draws a uint64 from the stream and never shrinks.
var whole = gen.Custom(
	func(r *rand.Rand) uint64 { return r.Uint64() },
	func(uint64) iter.Seq[uint64] { return func(func(uint64) bool) {} },
	func(uint64) bool { return true })

// at is the value whole draws at position i of the stream at seed, which
// the runner seeds as rand.NewPCG(seed, i).
func at(seed uint64, i int) uint64 { return rand.New(rand.NewPCG(seed, uint64(i))).Uint64() }

// mutated is a property over whole draws at fixed seed 5, with constructions
// c0 and c that build their base as is. Law l owes the history at
// checkpoint a, and law m owes no observation at checkpoint m. Its one
// calibration owes law l, and runs the mutant driver.
func mutated(id string, mutant goracle.Driver[uint64]) goracle.Property[uint64, any] {
	identity := func(h uint64) uint64 { return h }
	return goracle.Property[uint64, any]{
		ID: id, Law: law, Owns: []string{"x.go"},
		Histories: goracle.Generated[uint64]{
			Arbitrary: whole, Runs: 1, FixedSeeds: []uint64{5}, Bases: 1,
			Constructed: []goracle.ConstructedHistory[uint64]{{Name: "c0", Build: identity}, {Name: "c", Build: identity}},
		},
		Model: func(uint64, goracle.Trace) any { return nil },
		Driver: func(_ context.Context, h uint64, observe goracle.Observe) error {
			observe("a", h)
			return nil
		},
		Check: func(h uint64, tr goracle.Trace, _ any) *goracle.Violation {
			for _, o := range tr {
				if o.Checkpoint == "m" {
					return &goracle.Violation{Checkpoint: "m", Difference: "an observation at m"}
				}
			}
			return goracle.Differs[any]("a", "l", tr[len(tr)-1].Value, h)
		},
		Calibrations: []goracle.Calibration[uint64]{{Name: "c", Law: "l", Fault: goracle.Mutant(mutant)}},
	}
}

// wrongOn observes one more than the history where it is target, and the
// history itself elsewhere.
func wrongOn(target uint64) goracle.Driver[uint64] {
	return func(_ context.Context, h uint64, observe goracle.Observe) error {
		if h == target {
			h++
		}
		observe("a", h)
		return nil
	}
}

// TestMutantSearch searches mutants. The construction c, index 1, builds
// its candidate from the first fixed seed plus 1. Sample 37 is draw 37 at
// the first fixed seed. A mutant that only ever breaks law m fails, with
// the first three of its notes.
func TestMutantSearch(t *testing.T) {
	goracle.Run(t,
		mutated("built", wrongOn(at(6, 0))),
		mutated("sample", wrongOn(at(5, 37))),
		mutated("nowhere", func(_ context.Context, h uint64, observe goracle.Observe) error {
			observe("a", h)
			observe("m", 1)
			return nil
		}),
	)
}

// TestWarnFirst and TestWarnSecond register the same property, whose two
// calibrations search. Only the first registration warns.
func TestWarnFirst(t *testing.T) { goracle.Run(t, warned()) }

func TestWarnSecond(t *testing.T) { goracle.Run(t, warned()) }

// TestSearchWarning names the calibration that searches and the two
// controls of the probe, which search too, but not the one with a history.
func TestSearchWarning(t *testing.T) {
	goracle.Run(t, probed("mixed", []goracle.State{{Name: "big", Probe: "p#big"}},
		goracle.Calibration[int]{Name: "chooses", Law: "l", History: goracle.Fixed("high"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "searches", Law: "l", Fault: goracle.Corrupt(plusOne)},
	))
}

func warned() goracle.Property[int, any] {
	return enumerated("warned",
		goracle.Calibration[int]{Name: "a", Law: "l", Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "b", Law: "l", Fault: goracle.Corrupt(plusOne)},
	)
}

// probed is generated, with state big bound to probe p#big, which the
// driver enters for a history of 100 or more, as Predict says.
func probed(id string, states []goracle.State, calibrations ...goracle.Calibration[int]) goracle.Property[int, any] {
	p := generated(id, calibrations...)
	g := p.Histories.(goracle.Generated[int])
	g.States = states
	g.Fixed = []goracle.FixedHistory[int]{{Name: "high", History: 150}}
	p.Histories = g
	p.Predict = func(h int) map[string]bool { return map[string]bool{"big": h >= 100} }
	p.Driver = func(ctx context.Context, h int, observe goracle.Observe) error {
		probe.Report(ctx, "p#big", h >= 100)
		observe("a", h)
		return nil
	}
	return p
}

// TestOppositePremise binds the forced entered control to fixed history
// high, which already enters big, so that control fails. The forced not
// entered control runs construction c, the one that names big. A
// corruption the check passes on c is judged with the clean run's probe
// record, so no agreement law reports it.
func TestOppositePremise(t *testing.T) {
	goracle.Run(t, probed("opposite",
		[]goracle.State{{Name: "big", Probe: "p#big", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("high")}}},
		goracle.Calibration[int]{Name: "miss", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Corrupt(func(tr goracle.Trace, _ int) (goracle.Trace, bool) {
			return tr, true
		})},
	))
}

// TestRepeatedState declares big twice, bound to p#unused and then to
// p#big. Only p#big runs, so its agreement holds, big counts once per
// history, and only p#big has controls, which search.
func TestRepeatedState(t *testing.T) {
	goracle.Run(t, probed("repeated", []goracle.State{{Name: "big", Probe: "p#unused"}, {Name: "big", Probe: "p#big"}}))
}

// TestProbeSelectors registers nothing: each declaration binds a probe
// control's histories wrongly.
func TestProbeSelectors(t *testing.T) {
	twice := probed("twice", []goracle.State{{Name: "big", Probe: "p#big", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("high")}}})
	g := twice.Histories.(goracle.Generated[int])
	g.Constructed = append(slices.Clone(g.Constructed), goracle.ConstructedHistory[int]{Name: "d", Enters: []string{"big"}, Build: func(int) int { return 100 }})
	twice.Histories = g
	unprobed := probed("unprobed", []goracle.State{{Name: "big", Probe: "p#big"}})
	g = unprobed.Histories.(goracle.Generated[int])
	g.Measured = []goracle.State{{Name: "other", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("high")}}}
	unprobed.Histories = g
	goracle.Run(t, unprobed,
		probed("half", []goracle.State{{Name: "big", Probe: "p#big", Histories: goracle.ProbeHistories{Entered: goracle.Constructed("c")}}}),
		twice,
	)
}

// TestSpin runs a bound corruption, a bound mutant and both probe
// controls on clean runs whose controlled clock passes its budget. Each
// fails with the spin before the model, which panics, runs.
func TestSpin(t *testing.T) {
	p := probed("spin",
		[]goracle.State{{Name: "big", Probe: "p#big", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("high")}}},
		goracle.Calibration[int]{Name: "corrupt", Law: "l", History: goracle.Fixed("high"), Fault: goracle.Corrupt(plusOne)},
		goracle.Calibration[int]{Name: "mutant", Law: "l", History: goracle.Constructed("c"), Fault: goracle.Mutant(observing(1))},
	)
	p.Model = func(int, goracle.Trace) any { panic("the model judged a spin") }
	p.Driver = func(ctx context.Context, h int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, goracle.ClockOptions{}, func(ctx context.Context) error {
			probe.Report(ctx, "p#big", h >= 100)
			observe("a", h)
			<-ctx.Done()
			return ctx.Err()
		})
	}
	goracle.Run(t, p)
}
