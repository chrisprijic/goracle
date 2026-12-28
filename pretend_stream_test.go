package goracle

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A streamCase is a pretend property whose generator draws numbers, so that
// each history tells which seed and which draw it came from.
type streamCase struct {
	Runs, Multiplier int
	Bases            int // 0 for the default
	DrawnBases       int
	Built            []*int // the DrawnBases of each constructed history, or nil
	FixedSeeds       []uint64
	// Seed is the GORACLE_SEED of the run. Without one, the case runs twice.
	Seed *uint64
	// Breaks makes the histories whose number it divides break the law, or none
	// when it is 0 or the run draws its seed.
	Breaks uint64
}

// A numbered history is what the generator draws at one place.
type numbered struct {
	Number uint64
	// Edge is 0 or 99 more often in the first draws.
	Edge int
	// Built names the constructed history that made it, if one did.
	Built   string
	Smaller bool // It takes the place of a history that failed, and passes.
}

var anyNumbered = gen.Struct(
	gen.Field(func(n *numbered) *uint64 { return &n.Number }, anyOf((*rand.Rand).Uint64)),
	gen.Field(func(n *numbered) *int { return &n.Edge }, gen.NoShrink(gen.Integer(0, 99))),
	gen.Field(func(n *numbered) *string { return &n.Built }, anyOf(func(*rand.Rand) string { return "" })),
	gen.Field(func(n *numbered) *bool { return &n.Smaller }, anyOf(func(*rand.Rand) bool { return false }, true)),
)

// anyOf takes every value back, and offers the smaller ones in place of others.
func anyOf[T comparable](draw func(*rand.Rand) T, smaller ...T) gen.Arbitrary[T] {
	return gen.Custom(draw, func(from T) iter.Seq[T] {
		return func(yield func(T) bool) {
			for _, value := range smaller {
				if value == from || !yield(value) {
					return
				}
			}
		}
	}, func(T) bool { return true })
}

// drawnAt draws with the generator alone, and never through the runner.
func drawnAt(seed uint64, draw int) numbered {
	return anyNumbered.Draw(rand.New(rand.NewPCG(seed, uint64(draw))), draw).Value()
}

// A place is where a history came from.
type place struct {
	Seed    string // a number, or "the drawn seed + 1"
	Draw    int
	Built   string
	Smaller bool
}

type streamReport struct {
	Runs []streamRun
	// SameSeed says that two runs without a seed drew the same one.
	SameSeed bool
}

type streamRun struct {
	Units     map[string]streamUnit // the campaign's units
	SeedLines []seedLine            // of all units
}

type streamUnit struct {
	Ran    []place
	Replay string // what the Replay line of its failure selects
}

type seedLine struct{ Unit, Seed string }

// seedAt names the seed that a constructed history of the campaign at that seed
// uses, when random says that it is the run's. A drawn seed is another one in
// each run, so it has no number.
func (c streamCase) seedAt(seed uint64, random bool, k int) string {
	if random && c.Seed == nil {
		return fmt.Sprint("the drawn seed + ", k)
	}
	return fmt.Sprint(seed + uint64(k))
}

func builtName(k int) string { return fmt.Sprint("built ", k) }

func streamsOf(t *testing.T, c streamCase) (report streamReport, err error) {
	run, seed, err := c.run(t)
	report.Runs = append(report.Runs, run)
	if err != nil || c.Seed != nil {
		return report, err
	}
	run, second, err := c.run(t)
	return streamReport{append(report.Runs, run), seed == second}, err
}

// run runs every unit of the property once, in order. seed is the one that it
// printed last.
func (c streamCase) run(t *testing.T) (run streamRun, seed uint64, err error) {
	run.Units = map[string]streamUnit{}
	env := map[string]string{"GORACLE_RUNS_MULTIPLIER": fmt.Sprint(c.Multiplier)}
	if c.Seed != nil {
		env["GORACLE_SEED"] = fmt.Sprint(*c.Seed)
	}
	config, err := Config{}.Parse(env)
	if err != nil {
		return run, 0, err
	}
	var ranNow []numbered
	compiled, err := c.property(func(n numbered) { ranNow = append(ranNow, n) }).compile()
	if err != nil {
		return run, 0, err
	}
	units, err := compiled.generatedUnits(&collection{t: t, config: config})
	if err != nil {
		return run, 0, err
	}
	ran := map[string][]numbered{}
	for _, u := range units {
		ranNow = nil
		var out strings.Builder
		state := &unitState{t: t, out: &out, property: "pretend", name: u.raw}
		failure := state.run(func(state *unitState) error { return u.run(t, state) })
		for line := range strings.Lines(out.String()) {
			if logged, ok := strings.CutPrefix(line, "GORACLE_SEED "); ok {
				var printed struct {
					Property string
					Seed     uint64
				}
				if err := json.Unmarshal([]byte(logged), &printed); err != nil || printed.Property != "pretend" {
					return run, 0, fmt.Errorf("the seed line is %s", logged)
				}
				seed = printed.Seed
				run.SeedLines = append(run.SeedLines, seedLine{u.raw, c.seedAt(seed, true, 0)})
			}
		}
		if !strings.HasPrefix(u.raw, "fixed seed ") && !strings.HasPrefix(u.raw, "random seed: ") {
			continue
		}
		unit := streamUnit{}
		if failure != nil {
			unit.Replay = failure.Error()
			if line := replayIn.FindStringSubmatch(unit.Replay); line != nil {
				unit.Replay = selects(line[1], line[2], line[4])
			}
		}
		ran[u.raw], run.Units[u.raw] = ranNow, unit
	}

	places := c.places(seed)
	for name, unit := range run.Units {
		for _, n := range ran[name] {
			from, ok := places[numbered{Number: n.Number, Edge: n.Edge}]
			if !ok {
				from.Draw = -1 // The case has no such place.
			}
			from.Built, from.Smaller = n.Built, n.Smaller
			unit.Ran = append(unit.Ran, from)
		}
		run.Units[name] = unit
	}
	return run, seed, nil
}

func selects(seed, path, unit any) string { return fmt.Sprintf("%v at %v of %v", seed, path, unit) }

// places tells where each number is drawn from, for every seed that the case
// could use.
func (c streamCase) places(runSeed uint64) map[numbered]place {
	places := map[numbered]place{}
	for at, seed := range append([]uint64{runSeed}, c.FixedSeeds...) {
		for k := range len(c.Built) + 1 {
			for i := range 20 {
				places[drawnAt(seed+uint64(k), i)] = place{Seed: c.seedAt(seed, at == 0, k), Draw: i}
			}
		}
	}
	return places
}

func (c streamCase) breaks(n numbered) bool {
	return c.Seed != nil && c.Breaks != 0 && n.Number%c.Breaks == 0 && !n.Smaller
}

func (c streamCase) property(ran func(numbered)) Property[numbered, bool] {
	histories := Generated[numbered]{
		Arbitrary: anyNumbered, Runs: c.Runs, Bases: c.Bases, DrawnBases: c.DrawnBases, FixedSeeds: c.FixedSeeds,
		Fixed: []FixedHistory[numbered]{{Name: "a fixed one", History: numbered{Smaller: true}}},
	}
	for k, drawnBases := range c.Built {
		histories.Constructed = append(histories.Constructed, ConstructedHistory[numbered]{
			Name: builtName(k), DrawnBases: drawnBases,
			Build: func(base numbered) numbered { base.Built = builtName(k); return base },
		})
	}
	return Property[numbered, bool]{
		ID: "pretend", Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Histories: histories,
		Model:     func(numbered, Trace) bool { return false },
		Driver: func(_ context.Context, n numbered, observe Observe) error {
			ran(n)
			observe("broken", c.breaks(n))
			return nil
		},
		Check: func(_ numbered, trace Trace, expected bool) *Violation {
			return Differs("broken", "law", trace[0].Value, any(expected))
		},
	}
}

var anySeed = gen.ConstantFrom[uint64](0, 1, 2, 7, 1<<63, math.MaxUint64)

var anyStreamCase = gen.Struct(
	gen.Field(func(c *streamCase) *int { return &c.Runs }, gen.Integer(1, 5)),
	gen.Field(func(c *streamCase) *int { return &c.Multiplier }, gen.ConstantFrom(1, 1, 2, 3)),
	gen.Field(func(c *streamCase) *int { return &c.Bases }, gen.ConstantFrom(0, 0, 1, 2, 3, 9)),
	gen.Field(func(c *streamCase) *int { return &c.DrawnBases }, gen.ConstantFrom(0, 0, 1, 2, 3)),
	gen.Field(func(c *streamCase) *[]*int { return &c.Built }, gen.Slice(gen.ConstantFrom(nil, nil, nil, new(0), new(1), new(4)), 0, 3)),
	gen.Field(func(c *streamCase) *[]uint64 { return &c.FixedSeeds }, gen.UniqueSlice(anySeed, itself[uint64], 0, 3)),
	gen.Field(func(c *streamCase) **uint64 { return &c.Seed }, gen.OneOf(gen.Ptr(anySeed), gen.Ptr(anySeed), gen.Constant[*uint64](nil))),
	gen.Field(func(c *streamCase) *uint64 { return &c.Breaks }, anyOf(func(r *rand.Rand) uint64 {
		return []uint64{0, 0, 2, 5, 10, 20, 40}[r.IntN(7)]
	}, 0)),
)

func fixedSeedUnit(seed uint64) string { return fmt.Sprintf("fixed seed %d: ", seed) }

var anyAppendedCase = gen.Struct(
	gen.Field(func(c *appendedCase) *streamCase { return &c.Listed }, gen.Filter(anyStreamCase, func(c streamCase) bool { return c.Seed != nil })),
	gen.Field(func(c *appendedCase) **int { return &c.Appended }, gen.ConstantFrom(nil, new(0), new(4))),
)
