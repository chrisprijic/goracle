// goracle can only look for a smaller failing history when the generator can
// take that history back. So each history that somebody writes must be one that
// the generator could have drawn itself, or the test does not load.
//
// Say a history is a list of one to three payments, of $1 to $9 each.
//
//	Fixed: {4, 6}                       // loads
//	Fixed: {12}                         // does not load: no payment is $12
//	Constructed: add {1} to the base    // loads when the base has one or two payments
//
// goracle calls Build once while the test loads, on the first base at the first
// fixed seed. When that base is {2, 3} the test loads, and a later base {2, 3, 5}
// fails only the unit that draws it.
//
// A generator can also change what it draws, such as from cents to dollars. With
// gen.Map it cannot go back, so then no written history loads. With
// gen.MapBack it can.
//
// The driver loads a pretend property and runs its units. The plain Go version
// is TestMembershipInPlainGo.
//
// Limits: the other mistakes that a source can have belong to
// runner.registration. They all come first, except two units of one name. What each part of a generator takes back belongs to
// the tests of package gen.
package goracle

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A memberCase is a pretend property whose histories are lists of payments.
type memberCase struct {
	// Map is "none", "both ways" or "one way". It changes each payment when
	// OfItems is true, or the whole list.
	Map        string
	OfItems    bool
	FixedSeeds []uint64
	Fixed      [][]int
	Built      []memberBuild
	// Replays says that the variables select one history to replay.
	Replays bool
}

type memberBuild struct {
	Adds   []int // the payments that it puts before those of its base
	Panics bool
}

// A memberReport is what loads, and what runs after that.
type memberReport struct {
	// Refused is the history that the failure to load names, or "".
	Refused string
	Why     string
	// Built are the bases of each call of Build while the property loads, and
	// Units those of each campaign unit after that.
	Built []string
	Units map[string][]string
	// Failed are the units that fail, each before its driver runs.
	Failed []string
}

const (
	notTakenBack = "the generator cannot take it back"
	buildPanics  = "its Build panics"
)

func expectedMember(c memberCase) (report memberReport) {
	taken := func(payments []int) bool {
		outside := func(d int) bool { return d < 1 || d > 9 }
		return c.Map != "one way" && 1 <= len(payments) && len(payments) <= 3 && !slices.ContainsFunc(payments, outside)
	}
	base := func(seed uint64, k, draw int) []int {
		return c.arbitrary().Draw(rand.New(rand.NewPCG(seed+uint64(k), uint64(draw))), draw).Value()
	}

	for i, payments := range c.Fixed {
		if !taken(payments) {
			report.Refused, report.Why = fmt.Sprintf(`fixed history %d ("%s")`, i, fixedName(i)), notTakenBack
			return report
		}
	}
	first := uint64(0)
	if len(c.FixedSeeds) > 0 {
		first = c.FixedSeeds[0]
	}
	for k, b := range c.Built {
		payments := base(first, k, 0)
		report.Built = append(report.Built, fmt.Sprint(builtName(k), " from ", payments))
		if b.Panics {
			report.Why = buildPanics
		} else if !taken(slices.Concat(b.Adds, payments)) {
			report.Why = notTakenBack
		}
		if report.Why != "" {
			report.Refused = fmt.Sprintf("constructed history %q", builtName(k))
			return report
		}
	}

	// It loads, so only a later base can still build something else.
	if c.Replays {
		return report
	}
	report.Units = map[string][]string{}
	units := func(kind string, seed uint64) {
		for k, b := range c.Built {
			unit := kind + builtName(k)
			// build builds all of them before it looks at one.
			build := func(seed uint64, bases int) (fine bool) {
				fine = true
				for draw := range bases {
					payments := base(seed, k, draw)
					report.Units[unit] = append(report.Units[unit], fmt.Sprint(payments))
					fine = fine && taken(slices.Concat(b.Adds, payments))
				}
				if !fine {
					report.Failed = append(report.Failed, unit)
				}
				return fine
			}
			// The random unit has all bases at one seed. A fixed one also builds the
			// first ones at the run's seed, and drops them.
			if seed == memberSeed || build(seed, memberBases) {
				build(memberSeed, memberBases+1)
			}
		}
	}
	for _, seed := range c.FixedSeeds {
		units(fixedSeedUnit(seed), seed)
	}
	units("random seed: ", memberSeed)
	return report
}

const (
	memberBases = 2  // and one drawn base
	memberSeed  = 20 // where only the third base has three payments
)

func fixedName(i int) string { return fmt.Sprint("fixed ", i) }

func (c memberCase) arbitrary() gen.Arbitrary[[]int] {
	payment := gen.Integer(1, 9)
	if c.OfItems {
		payment = mapped(payment, c.Map)
	}
	payments := gen.Slice(payment, 1, 3)
	if !c.OfItems {
		payments = mapped(payments, c.Map)
	}
	return payments
}

// mapped changes nothing, but passes what a draws through a map of that kind.
func mapped[T any](a gen.Arbitrary[T], kind string) gen.Arbitrary[T] {
	switch kind {
	case "one way":
		return gen.Map(a, itself[T])
	case "both ways":
		return gen.MapBack(a, itself[T], func(v T) (T, bool) { return v, true })
	}
	return a
}

var (
	errNoRate = errors.New("no exchange rate")
	// refusedIn reads which history a failure to load names.
	refusedIn = regexp.MustCompile(`^pretend: (fixed history \d+ \("[^"]*"\)|constructed history "[^"]*")`)
)

func memberOf(t *testing.T, c memberCase) (report memberReport, err error) {
	source := Generated[[]int]{Arbitrary: c.arbitrary(), Runs: 3, Bases: memberBases, DrawnBases: 1, FixedSeeds: c.FixedSeeds}
	for i, payments := range c.Fixed {
		source.Fixed = append(source.Fixed, FixedHistory[[]int]{Name: fixedName(i), History: payments})
	}
	unit := "" // the one that runs
	for k, b := range c.Built {
		source.Constructed = append(source.Constructed, ConstructedHistory[[]int]{Name: builtName(k), Build: func(base []int) []int {
			if unit == "" {
				report.Built = append(report.Built, fmt.Sprint(builtName(k), " from ", base))
			} else if strings.Contains(unit, "seed") {
				report.Units[unit] = append(report.Units[unit], fmt.Sprint(base))
			}
			if b.Panics {
				panic(errNoRate)
			}
			return slices.Concat(b.Adds, base)
		}})
	}
	ran := 0
	compiled, err := Property[[]int, Trace]{
		ID: "pretend", Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Histories: source,
		Model:     func([]int, Trace) Trace { return nil },
		Driver:    func(context.Context, []int, Observe) error { ran++; return nil },
		Check:     Exact[[]int],
	}.compile()
	if err != nil {
		return report, err
	}
	env := map[string]string{"GORACLE_SEED": fmt.Sprint(memberSeed)}
	if c.Replays {
		env["GORACLE_PATH"], env["GORACLE_PROPERTY"], env["GORACLE_UNIT"] = "0", "pretend", "random seed: generated"
	}
	config, err := Config{}.Parse(env)
	if err != nil {
		return report, err
	}
	units, problem := compiled.generatedUnits(&collection{t: t, config: config})
	if problem != nil {
		report.Refused = problem.Error()
		if found := refusedIn.FindStringSubmatch(problem.Error()); found != nil {
			report.Refused = found[1]
		}
		report.Why = reasonIn(problem)
		return report, nil
	}
	if c.Replays {
		return report, nil
	}
	report.Units = map[string][]string{}
	for _, u := range units {
		ran, unit = 0, u.raw
		state := &unitState{t: t, out: new(strings.Builder), property: "pretend", name: u.raw}
		if failure := state.run(func(state *unitState) error { return u.run(t, state) }); failure != nil || ran == 0 {
			if why := reasonIn(failure); why != notTakenBack || ran > 0 {
				return report, fmt.Errorf("%s ran %d histories: %s", u.raw, ran, why)
			}
			report.Failed = append(report.Failed, u.raw)
		}
	}
	return report, nil
}

// reasonIn reads why a history was refused. The advice helps with a one-way map.
func reasonIn(failure error) string {
	var panicked *PanicError
	switch {
	case failure == nil:
		return ""
	case errors.As(failure, &panicked) && panicked.Phase == "build" && errors.Is(failure, errNoRate):
		return buildPanics
	case strings.Contains(failure.Error(), "the arbitrary cannot take it back") && strings.Contains(failure.Error(), "such as gen.Map without an inverse or gen.Chain"):
		return notTakenBack
	}
	return failure.Error()
}

var anyMemberCase = gen.Struct(
	gen.Field(func(c *memberCase) *string { return &c.Map }, mostly(gen.ConstantFrom("none", "both ways"), "one way", "one way")),
	gen.Field(func(c *memberCase) *bool { return &c.OfItems }, gen.Bool()),
	gen.Field(func(c *memberCase) *[]uint64 { return &c.FixedSeeds }, gen.UniqueSlice(anySeed, itself[uint64], 0, 3)),
	gen.Field(func(c *memberCase) *[][]int { return &c.Fixed }, gen.Slice(gen.OneOf(
		gen.Weight(9, gen.Slice(gen.Integer(1, 9), 1, 3)), gen.Slice(mostly(gen.Integer(1, 9), 0, 12), 0, 4),
	), 0, 3)),
	gen.Field(func(c *memberCase) *[]memberBuild { return &c.Built }, gen.Slice(gen.Struct(
		gen.Field(func(b *memberBuild) *[]int { return &b.Adds }, gen.Slice(mostly(gen.Integer(1, 9), 0, 12), 0, 2)),
		gen.Field(func(b *memberBuild) *bool { return &b.Panics }, mostly(gen.Constant(false), true)),
	), 0, 3)),
	gen.Field(func(c *memberCase) *bool { return &c.Replays }, mostly(gen.Constant(false), true)),
)

var memberSituations = []situation[memberCase]{
	member("a fixed history is not one that the generator draws", func(r memberReport, c memberCase) bool {
		return c.Map != "one way" && r.Refused == `fixed history 1 ("fixed 1")`
	}, func(c *memberCase) {
		c.Map, c.Fixed, c.Built = c.mapThatGoesBack(), [][]int{{4}, {12}}, []memberBuild{{}}
	}),
	member("a built history is not one that the generator draws", func(r memberReport, c memberCase) bool {
		return c.Map != "one way" && r.Refused == `constructed history "built 1"` && r.Why == notTakenBack
	}, func(c *memberCase) {
		c.Map, c.Fixed, c.Built = c.mapThatGoesBack(), [][]int{{4}}, []memberBuild{{}, {Adds: []int{0}}}
	}),
	member("a one-way map refuses a fixed history", func(r memberReport, c memberCase) bool {
		return c.Map == "one way" && strings.HasPrefix(r.Refused, "fixed")
	}, func(c *memberCase) { c.Map, c.Fixed = "one way", [][]int{{4}} }),
	member("a one-way map refuses a built history", func(r memberReport, c memberCase) bool {
		return c.Map == "one way" && strings.HasPrefix(r.Refused, "constructed")
	}, func(c *memberCase) { c.Map, c.Fixed, c.Built = "one way", [][]int{}, []memberBuild{{}} }),
	member("a one-way map has no written history to take back", func(r memberReport, c memberCase) bool { return c.Map == "one way" && r.Refused == "" },
		func(c *memberCase) { c.Map, c.Fixed, c.Built = "one way", [][]int{}, []memberBuild{} }),
	member("a map both ways takes back a fixed and a built history", func(r memberReport, c memberCase) bool {
		return c.Map == "both ways" && len(c.Fixed) > 0 && len(c.Built) > 0 && r.Refused == ""
	}, func(c *memberCase) { c.Map, c.Fixed, c.Built = "both ways", [][]int{{4}, {4, 6}}, []memberBuild{{}} }),
	member("a fixed and a built history are both refused", func(r memberReport, c memberCase) bool {
		return strings.HasPrefix(r.Refused, "fixed") && len(c.Built) > 0 && c.Built[0].Panics
	}, func(c *memberCase) { c.Fixed, c.Built = [][]int{{4, 0}}, []memberBuild{{Panics: true}} }),
	member("the first of two refused histories panics", func(r memberReport, c memberCase) bool {
		return r.Why == buildPanics && len(c.Built) == 2 && slices.Contains(c.Built[1].Adds, 0)
	}, func(c *memberCase) {
		c.Map, c.Fixed, c.Built = "none", [][]int{}, []memberBuild{{Panics: true}, {Adds: []int{0}}}
	}),
	member("only a later base builds what the generator cannot draw", func(r memberReport, _ memberCase) bool { return len(r.Failed) > 0 },
		func(c *memberCase) {
			*c = memberCase{"none", c.OfItems, []uint64{1, 7}, [][]int{}, []memberBuild{{Adds: []int{1}}}, false}
		}),
	member("only the drawn base builds what the generator cannot draw", func(r memberReport, _ memberCase) bool { return r.onlyDrawnBaseFails() },
		func(c *memberCase) {
			*c = memberCase{"none", c.OfItems, []uint64{0}, [][]int{}, []memberBuild{{Adds: []int{1}}}, false}
		}),
	member("a replay of a refused fixed history", func(r memberReport, c memberCase) bool { return c.Replays && strings.HasPrefix(r.Refused, "fixed") },
		func(c *memberCase) { c.Replays, c.Fixed = true, [][]int{{12}} }),
	member("a replay of a refused built history", func(r memberReport, c memberCase) bool {
		return c.Replays && strings.HasPrefix(r.Refused, "constructed")
	},
		func(c *memberCase) { c.Replays, c.Fixed, c.Built = true, [][]int{}, []memberBuild{{Panics: true}} }),
}

// onlyDrawnBaseFails says that the first history's unit at a fixed seed gets to
// the bases at memberSeed, and fails there.
func (r memberReport) onlyDrawnBaseFails() bool {
	return slices.ContainsFunc(r.Failed, func(unit string) bool {
		return strings.HasPrefix(unit, "fixed seed ") && strings.HasSuffix(unit, builtName(0)) && len(r.Units[unit]) == 2*memberBases+1
	})
}

func (c memberCase) mapThatGoesBack() string {
	if c.Map == "none" {
		return "none"
	}
	return "both ways"
}

// member is a case whose expected report holds what the situation is about.
func member(name string, holds func(memberReport, memberCase) bool, change func(*memberCase)) situation[memberCase] {
	return situation[memberCase]{
		name:  name,
		holds: func(c memberCase) bool { return holds(expectedMember(c), c) },
		build: func(c memberCase) memberCase { change(&c); return c },
	}
}

func TestMembership(t *testing.T) {
	Run(t, Property[memberCase, Trace]{
		ID: "runner.membership",
		Law: Law{
			Statement: "The arbitrary must take back each fixed history, and the history that each constructed one builds from its first base at the first fixed seed, or at seed 0 without one. " +
				"Otherwise the property does not load. The failure names the property and the history, a fixed one by its index and name, and says how to replace gen.Map. " +
				"A list that the arbitrary never draws is such a history, and so is one that passes a gen.Map without an inverse, whole or in its items. " +
				"With an inverse the same histories load, and without fixed or constructed histories such an arbitrary loads and runs. " +
				"A Build that panics while the property loads fails it too, and the failure keeps the panic's error. " +
				"The first such history decides: the fixed ones first, then the constructed ones, each built and checked in order. " +
				"All of this holds for a replay too.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "Lists of numbers, with at most one map, three fixed and three constructed histories, two bases and a drawn one. That a constructed history which a later base takes out of the grammar fails its unit is only true here, as upstream does not try it.",
		},
		Owns: []string{"generated.go#property.generatedUnits", "generated.go#property.takeBack", "campaign.go#campaigns.constructedBases", "campaign.go#campaigns.built", "campaign.go#campaigns.build"},
		Histories: Generated[memberCase]{
			Arbitrary:   anyMemberCase,
			FixedSeeds:  []uint64{1},
			Runs:        200,
			States:      statesOf(memberSituations),
			Constructed: constructedFrom(memberSituations),
		},
		Reached: reachedIn(memberSituations),
		Model:   func(c memberCase, _ Trace) Trace { return Trace{{"membership", expectedMember(c)}} },
		Driver: func(_ context.Context, c memberCase, observe Observe) error {
			report, err := memberOf(t, c)
			if err == nil {
				observe("membership", report)
			}
			return err
		},
		Check: Exact[memberCase],
		Calibrations: []Calibration[memberCase]{
			membersWrong("it loads all the same", "a fixed history is not one that the generator draws", func(r *memberReport) { *r = memberReport{} }),
			membersWrong("it names the wrong history", "a built history is not one that the generator draws", func(r *memberReport) {
				r.Refused = `constructed history "built 0"`
			}),
			membersWrong("a map both ways is as bad as one way", "a map both ways takes back a fixed and a built history", func(r *memberReport) {
				r.Refused, r.Why = `fixed history 0 ("fixed 0")`, notTakenBack
			}),
			membersWrong("a generator with a one-way map never loads", "a one-way map has no written history to take back", func(r *memberReport) { r.Why = notTakenBack }),
			membersWrong("the panic of a Build is lost", "the first of two refused histories panics", func(r *memberReport) { r.Why = notTakenBack }),
			membersWrong("it builds the second history first", "the first of two refused histories panics", func(r *memberReport) {
				r.Refused, r.Why = `constructed history "built 1"`, notTakenBack
			}),
			membersWrong("the constructed histories come first", "a fixed and a built history are both refused", func(r *memberReport) {
				r.Refused, r.Why = `constructed history "built 0"`, buildPanics
			}),
			membersWrong("a unit runs what the generator cannot draw", "only a later base builds what the generator cannot draw", func(r *memberReport) { r.Failed = nil }),
			membersWrong("a unit runs a drawn base that the generator cannot draw", "only the drawn base builds what the generator cannot draw", func(r *memberReport) { r.Failed = nil }),
			membersWrong("a replay loads all the same", "a replay of a refused built history", func(r *memberReport) { *r = memberReport{} }),
		},
	})
}

// membersWrong is a runner that reports something else.
func membersWrong(name, history string, change func(*memberReport)) Calibration[memberCase] {
	return Calibration[memberCase]{
		Name: name, History: Constructed(history), Law: "membership",
		Fault: Corrupt(func(trace Trace, _ memberCase) (Trace, bool) {
			report := trace[0].Value.(memberReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}
