package goracle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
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
	// LeftOut is how many units do not run, from the first on, as when go test
	// -run selects later ones.
	LeftOut int
	// Breaks chooses the places that break the law, about one in eight, or none
	// when it is 0.
	Breaks int
	// SmallerBreaks says that the smaller history breaks it too.
	SmallerBreaks bool
}

// A numbered history is what the generator draws at one place.
type numbered struct {
	Number uint64
	// Edge is 0 or 99 more often in the first draws.
	Edge int
	// Built names the constructed history that made it, if one did.
	Built   string
	Smaller bool // It takes the place of a history that failed.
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
	Replay string   // what the Replay line of its failure selects
	Again  []place  // what that line runs, when it breaks the law too
	Prints []string // the seeds that this run prints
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

func (c streamCase) breaks(p place) bool {
	hash := fnv.New64a()
	_, _ = fmt.Fprint(hash, p.Seed, " ", p.Draw)
	return c.Breaks != 0 && (c.SmallerBreaks || !p.Smaller) && rand.New(rand.NewPCG(uint64(c.Breaks), hash.Sum64())).IntN(8) == 0
}

func builtName(k int) string { return fmt.Sprint("built ", k) }

func fixedSeedUnit(seed uint64) string { return fmt.Sprintf("fixed seed %d: ", seed) }

func selects(seed, path, unit any) string { return fmt.Sprintf("%v at %v of %v", seed, path, unit) }

func streamsOf(t *testing.T, c streamCase) (report streamReport, err error) {
	first, seed, err := c.run(t)
	if err != nil || c.Seed != nil {
		return streamReport{Runs: []streamRun{first}}, err
	}
	second, other, err := c.run(t)
	return streamReport{[]streamRun{first, second}, len(first.SeedLines) > 0 && seed == other}, err
}

// run runs the units of the property in order, and then the Replay line of each
// that fails. seed is the one that it printed last.
func (c streamCase) run(t *testing.T) (run streamRun, seed uint64, err error) {
	run.Units = map[string]streamUnit{}
	env := map[string]string{"GORACLE_RUNS_MULTIPLIER": fmt.Sprint(c.Multiplier)}
	if c.Seed != nil {
		env["GORACLE_SEED"] = fmt.Sprint(*c.Seed)
	}
	r := &streamRunner{streamCase: c, id: "pretend", places: map[numbered]place{}}
	for _, fixed := range c.FixedSeeds {
		r.learn(fixed, false)
	}
	units, err := r.load(t, env)
	if err != nil {
		return run, 0, err
	}
	for _, u := range units[min(c.LeftOut, len(units)):] {
		ran, failure := r.runUnit(t, u.raw, u.run)
		for _, seed := range r.printedSeeds() {
			r.seed = seed
			r.learn(seed, true)
			run.SeedLines = append(run.SeedLines, seedLine{u.raw, c.seedAt(seed, true, 0)})
		}
		if !strings.HasPrefix(u.raw, "fixed seed ") && !strings.HasPrefix(u.raw, "random seed: ") {
			continue
		}
		unit := streamUnit{Ran: ran}
		if failure != nil {
			line := replayIn.FindStringSubmatch(failure.Error())
			if line == nil {
				return run, 0, failure
			}
			nameOf := func(seed string) string {
				if c.Seed == nil && len(run.SeedLines) > 0 && seed == fmt.Sprint(r.seed) {
					return c.seedAt(r.seed, true, 0)
				}
				return seed
			}
			unit.Replay = selects(nameOf(line[1]), line[2], line[4])
			var printed []uint64
			if unit.Again, printed, err = r.replay(t, line); err != nil {
				return run, 0, err
			}
			for _, seed := range printed {
				unit.Prints = append(unit.Prints, nameOf(fmt.Sprint(seed)))
			}
		}
		run.Units[u.raw] = unit
	}
	return run, r.seed, nil
}

// A streamRunner runs a streamCase through the real runner.
type streamRunner struct {
	streamCase
	id     string          // the property's
	out    strings.Builder // of the running unit
	seed   uint64          // the one that a unit printed last
	places map[numbered]place
	ran    []place // by the running unit
}

func (r *streamRunner) load(t *testing.T, env map[string]string) ([]unit, error) {
	config, err := Config{}.Parse(env)
	if err != nil {
		return nil, err
	}
	compiled, err := r.property().compile()
	if err != nil {
		return nil, err
	}
	return compiled.generatedUnits(&collection{t: t, config: config})
}

func (r *streamRunner) runUnit(t *testing.T, name string, do func(*testing.T, *unitState) error) (ran []place, failure error) {
	r.ran = nil
	r.out.Reset()
	state := &unitState{t: t, out: &r.out, property: r.id, name: name}
	failure = state.run(func(state *unitState) error { return do(t, state) })
	return r.ran, failure
}

// replay runs a Replay line, which is a new process in a real run. It returns
// what breaks the law there, and the seeds that it prints.
func (r *streamRunner) replay(t *testing.T, line []string) (ran []place, printed []uint64, err error) {
	again := &streamRunner{streamCase: r.streamCase, id: r.id, places: r.places}
	units, err := again.load(t, map[string]string{
		"GORACLE_SEED": line[1], "GORACLE_PATH": line[2], "GORACLE_PROPERTY": line[3], "GORACLE_UNIT": line[4],
	})
	if err != nil {
		return nil, nil, err
	}
	for _, u := range units {
		if u.raw != line[4] {
			continue
		}
		ran, failure := again.runUnit(t, u.raw, u.replay)
		if broken := (*ViolationError)(nil); failure != nil && !errors.As(failure, &broken) {
			return nil, nil, failure
		}
		if failure == nil {
			ran = nil
		}
		return ran, again.printedSeeds(), nil
	}
	return nil, nil, nil
}

// printedSeeds reads the seed lines of the running unit.
func (r *streamRunner) printedSeeds() (seeds []uint64) {
	for line := range strings.Lines(r.out.String()) {
		var printed struct {
			Property string
			Seed     uint64
		}
		logged, ok := strings.CutPrefix(line, "GORACLE_SEED ")
		if ok && json.Unmarshal([]byte(logged), &printed) == nil && printed.Property == r.id {
			seeds = append(seeds, printed.Seed)
		}
	}
	return seeds
}

// learn draws what the streams at a seed hold.
func (r *streamRunner) learn(seed uint64, random bool) {
	for k := range len(r.Built) + 1 {
		for i := range 20 {
			r.places[drawnAt(seed+uint64(k), i)] = place{Seed: r.seedAt(seed, random, k), Draw: i}
		}
	}
}

// placeOf finds where a history was drawn. The runner prints the run's seed
// before it draws at it.
func (r *streamRunner) placeOf(n numbered) place {
	drawn := numbered{Number: n.Number, Edge: n.Edge}
	if _, ok := r.places[drawn]; !ok {
		for _, seed := range r.printedSeeds() {
			r.learn(seed, true)
		}
	}
	from, ok := r.places[drawn]
	if !ok {
		from.Draw = -1 // The case has no such place.
	}
	from.Built, from.Smaller = n.Built, n.Smaller
	return from
}

func (r *streamRunner) property() Property[numbered, bool] {
	histories := Generated[numbered]{
		Arbitrary: anyNumbered, Runs: r.Runs, Bases: r.Bases, DrawnBases: r.DrawnBases, FixedSeeds: r.FixedSeeds,
		Fixed: []FixedHistory[numbered]{{Name: "a fixed one", History: numbered{Smaller: true}}},
	}
	for k, drawnBases := range r.Built {
		histories.Constructed = append(histories.Constructed, ConstructedHistory[numbered]{
			Name: builtName(k), DrawnBases: drawnBases,
			Build: func(base numbered) numbered { base.Built = builtName(k); return base },
		})
	}
	return Property[numbered, bool]{
		ID: r.id, Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Histories: histories,
		Model:     func(numbered, Trace) bool { return false },
		Driver: func(_ context.Context, n numbered, observe Observe) error {
			from := r.placeOf(n)
			r.ran = append(r.ran, from)
			observe("broken", r.breaks(from))
			return nil
		},
		Check: func(_ numbered, trace Trace, expected bool) *Violation {
			return Differs("broken", "law", trace[0].Value, any(expected))
		},
		Calibrations: []Calibration[numbered]{{Name: "planted", History: Fixed("a fixed one"), Law: "law", Fault: alwaysReports[numbered](true)}},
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
	gen.Field(func(c *streamCase) *int { return &c.LeftOut }, gen.ConstantFrom(0, 0, 0, 1, 2, 4)),
	gen.Field(func(c *streamCase) *int { return &c.Breaks }, gen.OneOf(gen.Constant(0), gen.Integer(1, 1_000))),
	gen.Field(func(c *streamCase) *bool { return &c.SmallerBreaks }, gen.Bool()),
)

// An appendedCase is a pretend property, and one with one more constructed
// history at the end of its list.
type appendedCase struct {
	Listed   streamCase
	Appended *int // the new history's own DrawnBases, or nil
}

var anyAppendedCase = gen.Struct(
	gen.Field(func(c *appendedCase) *streamCase { return &c.Listed }, gen.Filter(anyStreamCase, func(c streamCase) bool { return c.Seed != nil && c.LeftOut == 0 })),
	gen.Field(func(c *appendedCase) **int { return &c.Appended }, gen.ConstantFrom(nil, new(0), new(4))),
)
