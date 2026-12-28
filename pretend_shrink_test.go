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
	Tests    []shrinkTest // the first one is drawn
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
	// Back says that the generator offers this test in place of the one that is
	// that many before it. The campaign draws a test that has none there.
	Back int
	// AlsoDrawn says that the campaign draws a test that it can be offered.
	AlsoDrawn bool
}

func (c shrinkCase) offered(test int) bool {
	return 0 < c.Tests[test].Back && c.Tests[test].Back <= test
}

// drawn are the tests that the campaign draws, in order.
func (c shrinkCase) drawn() (tests []int) {
	for i, test := range c.Tests {
		if !c.offered(i) || test.AlsoDrawn {
			tests = append(tests, i)
		}
	}
	return tests
}

// smaller are the tests that the generator offers in place of one, in order.
func (c shrinkCase) smaller(than int) (tests []int) {
	for i, test := range c.Tests {
		if c.offered(i) && i-test.Back == than {
			tests = append(tests, i)
		}
	}
	return tests
}

// A shrinkReport is what a failing unit reports, and what its Replay line does.
type shrinkReport struct {
	Campaign, Replay unitReport
}

type unitReport struct {
	Ran   []int // the tests that it ran, in order
	Blame blame
	Shown int    // the counterexample
	Path  string // "" without a counterexample
}

var (
	pathIn  = regexp.MustCompile(` failed at path ([\d:]+)[,.]`)
	shownIn = regexp.MustCompile(`(?m)^Counterexample: \{"Test":(\d+)`)
	// replayIn reads the line for any shell.
	replayIn = regexp.MustCompile(`(?m)^Replay.*?GORACLE_SEED\W+(\d+).*?GORACLE_PATH\W+([\d:]+).*?GORACLE_PROPERTY\W+(\w+).*?GORACLE_UNIT\W+([\w: ]+)`)
)

func shrinkOf(t *testing.T, c shrinkCase) (report shrinkReport, err error) {
	name := "generated"
	if len(c.Promises) > 0 {
		name = "built"
	}
	env := map[string]string{}
	if c.PlantedBug {
		env["GORACLE_MUTANT"] = "x.go:1:1"
	}
	s, err := c.load(t, env)
	if err != nil {
		return report, err
	}
	unitName := "fixed seed 1: " + name
	if c.Random {
		backward := c.drawn()
		slices.Reverse(backward)
		s.runUnit(t, unitName, backward)
		unitName = "random seed: " + name
	}
	var text string
	report.Campaign, text = s.runUnit(t, unitName, c.drawn())
	line := replayIn.FindStringSubmatch(text)
	if line == nil {
		return report, nil
	}
	if kept := s.unit.replay; kept == nil || line[1] != fmt.Sprint(kept.Seed) || line[2] != kept.Path || line[4] != kept.Unit {
		report.Replay.Blame.On = "the evidence has another replay"
		return report, nil
	}

	again, err := c.load(t, map[string]string{
		"GORACLE_SEED": line[1], "GORACLE_PATH": line[2], "GORACLE_PROPERTY": line[3], "GORACLE_UNIT": line[4],
	})
	if err != nil {
		return report, err
	}
	again.streams = s.streams
	report.Replay, _ = again.runUnit(t, line[4], nil)
	return report, nil
}

// A shrinkRun runs a shrinkCase through the real runner.
type shrinkRun struct {
	pretendRun
	campaign shrinkCase
	units    []unit
	toDraw   []int // what the generator draws from new streams, in order
	// streams are the tests drawn so far, by the first number of their stream,
	// so a replay draws what the campaign drew only from the same stream.
	streams map[uint64]int
	ranNow  []int // the tests that the running unit ran
}

func (c shrinkCase) load(t *testing.T, env map[string]string) (s *shrinkRun, err error) {
	s = &shrinkRun{campaign: c, pretendRun: pretendRun{property: c.Property, env: env}}
	for _, test := range c.Tests {
		s.tests = append(s.tests, test.Events)
	}
	s.tests = append(s.tests, nil) // What a stream draws that has nothing to draw.
	s.units, err = s.pretendRun.units(t, s.source())
	return s, err
}

func (s *shrinkRun) source() Property[pretendHistory, Trace] {
	arbitrary := gen.Custom(s.draw, s.smaller, func(pretendHistory) bool { return true })
	count := len(s.campaign.drawn())
	histories := Generated[pretendHistory]{Arbitrary: arbitrary, FixedSeeds: []uint64{1}, Runs: count, Bases: count, Measured: s.property.measured()}
	if len(s.campaign.Promises) > 0 {
		for _, state := range s.campaign.Promises {
			histories.States = append(histories.States, State{Name: state})
		}
		histories.Constructed = []ConstructedHistory[pretendHistory]{{
			Name: "built", Enters: s.campaign.Promises, Build: func(base pretendHistory) pretendHistory { return base },
		}}
	} else {
		// A mapped generator cannot take a test back. Only a built one needs that.
		histories.Arbitrary = gen.Map(arbitrary, func(h pretendHistory) pretendHistory { return h })
	}
	p := s.declare(histories)
	p.Timeout = s.campaign.Timeout
	drive := p.Driver
	p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
		s.ranNow = append(s.ranNow, h.Test)
		if len(s.ranNow) == 1 {
			s.pass(2 * s.unit.timeout / 5) // Not half yet.
		}
		if len(s.ranNow) == s.campaign.HalfAt && !s.campaign.Slow {
			s.pass(s.unit.timeout / 10)
		}
		return drive(ctx, h, observe)
	}
	return p
}

func (s *shrinkRun) draw(stream *rand.Rand) pretendHistory {
	first := stream.Uint64()
	test, ok := s.streams[first]
	if !ok {
		test = len(s.campaign.Tests)
		if len(s.toDraw) > 0 {
			test, s.toDraw = s.toDraw[0], s.toDraw[1:]
			s.streams[first] = test
		}
	}
	return s.history(test)
}

func (s *shrinkRun) smaller(h pretendHistory) iter.Seq[pretendHistory] {
	return func(yield func(pretendHistory) bool) {
		for _, test := range s.campaign.smaller(h.Test) {
			if s.campaign.Slow && s.campaign.HalfAt > 0 && len(s.ranNow) >= s.campaign.HalfAt {
				s.pass(s.unit.timeout / 10)
			}
			if !yield(s.history(test)) {
				return
			}
		}
	}
}

// pass moves the deadline of the running unit, as if that time had passed.
func (s *shrinkRun) pass(d time.Duration) {
	if s.unit.timeout > 0 {
		s.unit.deadline = s.unit.deadline.Add(-d)
	}
}

// runUnit runs the unit of that name, or replays it when toDraw is nil.
func (s *shrinkRun) runUnit(t *testing.T, name string, toDraw []int) (report unitReport, text string) {
	at := slices.IndexFunc(s.units, func(u unit) bool { return u.raw == name })
	if at < 0 {
		return unitReport{Blame: blame{On: "no unit"}}, ""
	}
	do := s.units[at].replay
	if toDraw != nil {
		do, s.toDraw, s.streams = s.units[at].run, toDraw, make(map[uint64]int)
	}
	s.ranNow = nil
	s.unit = &unitState{t: t, out: &s.printed, property: "pretend", name: name, timeout: s.campaign.Timeout}
	failure := s.unit.run(func(state *unitState) error { return do(t, state) })
	report.Ran, report.Blame = s.ranNow, s.property.blamed(failure)
	if failure == nil {
		return report, ""
	}
	if path := pathIn.FindStringSubmatch(failure.Error()); path != nil {
		report.Path = path[1]
	}
	if shown := shownIn.FindStringSubmatch(failure.Error()); shown != nil {
		_, _ = fmt.Sscan(shown[1], &report.Shown)
	}
	return report, failure.Error()
}

// anyShrinkCase draws one to ten tests, most of which break one law.
var anyShrinkCase = gen.Struct(
	gen.Field(func(c *shrinkCase) *pretendProperty { return &c.Property }, anyProperty),
	gen.Field(func(c *shrinkCase) *[]shrinkTest { return &c.Tests }, gen.Slice(gen.Struct(
		gen.Field(func(s *shrinkTest) *[]event { return &s.Events }, gen.Slice(gen.ConstantFrom(shrinkEvents...), 1, 2)),
		gen.Field(func(s *shrinkTest) *int { return &s.Back }, gen.ConstantFrom(0, 1, 1, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 4, 4, 5)),
		gen.Field(func(s *shrinkTest) *bool { return &s.AlsoDrawn }, gen.ConstantFrom(append(make([]bool, 15), true)...)),
	), 1, 10)),
	gen.Field(func(c *shrinkCase) *[]string { return &c.Promises }, gen.ConstantFrom(nil, nil, nil, nil, []string{"refunded"}, []string{"used up"}, bothStates)),
	gen.Field(func(c *shrinkCase) *bool { return &c.Random }, gen.Bool()),
	gen.Field(func(c *shrinkCase) *bool { return &c.PlantedBug }, gen.ConstantFrom(append(make([]bool, 15), true)...)),
	gen.Field(func(c *shrinkCase) *time.Duration { return &c.Timeout }, gen.ConstantFrom(0, time.Hour, NoTimeout, -time.Hour)),
	gen.Field(func(c *shrinkCase) *int { return &c.HalfAt }, gen.ConstantFrom(0, 0, 0, 0, 1, 2, 3, 4, 5, 6)),
	gen.Field(func(c *shrinkCase) *bool { return &c.Slow }, gen.Bool()),
)

// shrinkEvents has one law more often, so that a smaller test often fails as the
// first one did. Its tests end in time. recordsTooDeep is slow, so it is rare.
var shrinkEvents = slices.Concat(
	[]event{recordsTooDeep},
	slices.Repeat([]event{goesWell, breaksRefundLaw, misspellsState, recordsNonData, comparesTooDeep}, 2),
	slices.Repeat([]event{refunds, usesUpBudget, stopsEarly, driverFails, spinsClock}, 4),
	slices.Repeat([]event{breaksPaymentLaw}, 32),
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
