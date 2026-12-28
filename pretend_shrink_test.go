package goracle

import (
	"context"
	"fmt"
	"iter"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

// A shrinkCase is a pretend campaign whose generator knows which smaller tests
// it offers in place of each test.
type shrinkCase struct {
	Property pretendProperty
	Tests    []shrinkTest // at least one
	// Promises are the states that a drawn test must enter. When there are any,
	// a constructed history that names them builds the drawn tests.
	Promises []string
	// Random says that the unit is the one with a random seed. It runs after the
	// one with a fixed seed, which draws the same tests from last to first.
	Random bool
	// PlantedBug says that this is a copy with a planted bug, as in goracle gaps.
	PlantedBug bool
	Timeout    time.Duration
	// HalfAt is the run, counted from 1, in which half of the unit's time passes,
	// or 0. When the generator is Slow, it passes there instead, the next time
	// that the generator makes a smaller test.
	HalfAt int
	Slow   bool
}

type shrinkTest struct {
	Events []event
	// InPlaceOf is the test, counted from 0, that the generator offers this one
	// in place of. The campaign draws a test that no earlier one can offer.
	InPlaceOf int
	// AlsoDrawn says that the campaign draws a test that it can be offered.
	AlsoDrawn bool
}

// drawn are the tests that the campaign draws, in order.
func (c shrinkCase) drawn() (tests []int) {
	for i, test := range c.Tests {
		if test.InPlaceOf >= i || test.AlsoDrawn {
			tests = append(tests, i)
		}
	}
	return tests
}

// smaller are the tests that the generator offers in place of one, in order.
func (c shrinkCase) smaller(than int) (tests []int) {
	for i, test := range c.Tests {
		if test.InPlaceOf == than && than < i {
			tests = append(tests, i)
		}
	}
	return tests
}

func (c shrinkCase) events() (all [][]event) {
	for _, test := range c.Tests {
		all = append(all, test.Events)
	}
	return all
}

// A shrinkReport is what a unit ran, and what it reports when it fails in time.
type shrinkReport struct {
	Ran   []int
	Blame blame
	Shown int    // the counterexample
	Path  string // "" without a counterexample
	// Replayed is what the Replay line runs, and ReplayBlame what that blames.
	Replayed    []int
	ReplayBlame blame
}

var (
	pathIn  = regexp.MustCompile(` failed at path ([\d:]+)[,.]`)
	shownIn = regexp.MustCompile(`(?m)^Counterexample: \{"Test":(\d+)`)
)

func shrinkOf(t *testing.T, c shrinkCase) (shrinkReport, error) {
	name := "generated"
	if len(c.Promises) > 0 {
		name = "built"
	}
	env := map[string]string{}
	if c.PlantedBug {
		env["GORACLE_MUTANT"] = "x.go:1:1"
	}
	s, units, err := c.load(t, env)
	if err != nil {
		return shrinkReport{}, err
	}
	s.draws = c.drawn()
	slices.Reverse(s.draws)
	report := s.runUnit(t, units, "fixed seed 1: "+name)
	if c.Random {
		s.draws = c.drawn()
		report = s.runUnit(t, units, "random seed: "+name)
	}
	line := s.unit.replay
	if report.Path == "" || line == nil {
		return report, nil
	}

	again, units, err := c.load(t, map[string]string{
		"GORACLE_SEED": fmt.Sprint(line.Seed), "GORACLE_PATH": line.Path, "GORACLE_PROPERTY": "pretend", "GORACLE_UNIT": line.Unit,
	})
	if err != nil {
		return shrinkReport{}, err
	}
	// A replay draws one test alone, which this generator has to be told.
	var first int
	if _, err := fmt.Sscan(line.Path, &first); err != nil {
		return shrinkReport{}, err
	}
	again.draws = s.draws[first:]
	replayed := again.runUnit(t, units, line.Unit)
	report.Replayed, report.ReplayBlame = replayed.Ran, replayed.Blame
	return report, nil
}

// A shrinkRun runs a shrinkCase through the real runner.
type shrinkRun struct {
	pretendRun
	shrinkCase
	draws  []int // what the generator draws from now on, over and over
	next   int
	ranNow []int // the tests that the running unit ran
}

func (c shrinkCase) load(t *testing.T, env map[string]string) (*shrinkRun, []unit, error) {
	s := &shrinkRun{shrinkCase: c, pretendRun: pretendRun{property: c.Property, tests: c.events(), env: env}}
	units, err := s.units(t, s.source())
	return s, units, err
}

func (s *shrinkRun) source() Property[pretendHistory, Trace] {
	count := len(s.drawn())
	s.draws = s.drawn()
	arbitrary := gen.Custom(
		func(*rand.Rand) pretendHistory { s.next++; return s.history(s.draws[(s.next-1)%len(s.draws)]) },
		func(h pretendHistory) iter.Seq[pretendHistory] {
			return func(yield func(pretendHistory) bool) {
				for _, test := range s.smaller(h.Test) {
					if s.Slow && s.HalfAt > 0 && len(s.ranNow) >= s.HalfAt {
						s.pass(s.unit.timeout / 10)
					}
					if !yield(s.history(test)) {
						return
					}
				}
			}
		},
		func(pretendHistory) bool { return true },
	)
	histories := Generated[pretendHistory]{Arbitrary: arbitrary, FixedSeeds: []uint64{1}, Runs: count, Bases: count, Measured: s.shrinkCase.Property.measured()}
	if len(s.Promises) > 0 {
		for _, state := range s.Promises {
			histories.States = append(histories.States, State{Name: state})
		}
		histories.Constructed = []ConstructedHistory[pretendHistory]{{
			Name: "built", Enters: s.Promises, Build: func(base pretendHistory) pretendHistory { return base },
		}}
	} else {
		// A mapped generator cannot take a test back. Only a built one needs that.
		histories.Arbitrary = gen.Map(arbitrary, func(h pretendHistory) pretendHistory { return h })
	}
	p := s.declare(histories)
	p.Timeout = s.Timeout
	drive := p.Driver
	p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
		s.ranNow = append(s.ranNow, h.Test)
		if len(s.ranNow) == 1 {
			s.pass(2 * s.unit.timeout / 5) // Not half yet.
		}
		if len(s.ranNow) == s.HalfAt && !s.Slow {
			s.pass(s.unit.timeout / 10)
		}
		return drive(ctx, h, observe)
	}
	return p
}

// pass moves the deadline of the running unit, as if that time had passed.
func (s *shrinkRun) pass(d time.Duration) {
	if s.unit.timeout > 0 {
		s.unit.deadline = s.unit.deadline.Add(-d)
	}
}

func (s *shrinkRun) runUnit(t *testing.T, units []unit, name string) (report shrinkReport) {
	at := slices.IndexFunc(units, func(u unit) bool { return u.raw == name })
	if at < 0 {
		return shrinkReport{Blame: blame{On: "no unit"}}
	}
	do := units[at].run
	if s.env["GORACLE_PATH"] != "" {
		do = units[at].replay
	}
	s.next, s.ranNow = 0, nil
	s.unit = &unitState{t: t, out: &s.printed, property: "pretend", name: name, timeout: s.Timeout}
	failure := s.unit.run(func(state *unitState) error { return do(t, state) })
	report.Ran, report.Blame = s.ranNow, s.property.blamed(failure)
	if failure == nil || report.Blame.On == "timeout" {
		return report
	}
	if path := pathIn.FindStringSubmatch(failure.Error()); path != nil {
		report.Path = path[1]
	}
	if shown := shownIn.FindStringSubmatch(failure.Error()); shown != nil {
		_, _ = fmt.Sscan(shown[1], &report.Shown)
	}
	return report
}

// lastOffering is the last test that can have smaller ones, so most tests have
// some.
const lastOffering = 4

// anyShrinkCase draws one to ten tests, most of which fail.
var anyShrinkCase = gen.Struct(
	gen.Field(func(c *shrinkCase) *pretendProperty { return &c.Property }, anyProperty),
	gen.Field(func(c *shrinkCase) *[]shrinkTest { return &c.Tests }, gen.Slice(gen.Struct(
		gen.Field(func(s *shrinkTest) *[]event { return &s.Events }, gen.Slice(gen.ConstantFrom(shrinkEvents...), 0, 2)),
		gen.Field(func(s *shrinkTest) *int { return &s.InPlaceOf }, gen.Integer(0, lastOffering)),
		gen.Field(func(s *shrinkTest) *bool { return &s.AlsoDrawn }, gen.ConstantFrom(false, false, false, false, false, false, false, true)),
	), 1, 10)),
	gen.Field(func(c *shrinkCase) *[]string { return &c.Promises }, gen.ConstantFrom(nil, nil, nil, nil, []string{"refunded"}, []string{"used up"}, bothStates)),
	gen.Field(func(c *shrinkCase) *bool { return &c.Random }, gen.Bool()),
	gen.Field(func(c *shrinkCase) *bool { return &c.PlantedBug }, gen.ConstantFrom(false, false, false, false, false, false, false, true)),
	gen.Field(func(c *shrinkCase) *time.Duration { return &c.Timeout }, gen.ConstantFrom(0, time.Hour, NoTimeout, -time.Hour)),
	gen.Field(func(c *shrinkCase) *int { return &c.HalfAt }, gen.ConstantFrom(0, 0, 0, 0, 1, 2, 3, 4, 5, 6)),
	gen.Field(func(c *shrinkCase) *bool { return &c.Slow }, gen.Bool()),
)

// shrinkEvents has one law more often, so that a smaller test often fails as the
// first one did. It leaves out recordsTooDeep, which is slow and fails as
// comparesTooDeep does.
var shrinkEvents = slices.Concat(
	[]event{goesWell, refunds, usesUpBudget, misspellsState, stopsEarly, driverFails, recordsNonData, comparesTooDeep, timesOut, timesOutLate},
	[]event{breaksRefundLaw, refunds, usesUpBudget, stopsEarly, driverFails},
	slices.Repeat([]event{breaksPaymentLaw}, 6),
)

// oneShrink is a case of exactly these tests, with a time that does not run out.
func oneShrink(name string, change func(*shrinkCase), tests ...shrinkTest) situation[shrinkCase] {
	build := func(c shrinkCase) shrinkCase {
		c = shrinkCase{Property: c.Property, Tests: tests, Random: c.Random}
		c.Property.StrictModel = false
		change(&c)
		return c
	}
	return situation[shrinkCase]{name: name, build: build, holds: func(c shrinkCase) bool { return reflect.DeepEqual(c, build(c)) }}
}
