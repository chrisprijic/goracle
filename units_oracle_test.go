// A campaign that failed on Monday must run the same histories on Tuesday, and
// a new example must not change which ones the others get.
//
// Say a budget's test has the fixed seed 5, a runs count of 3, and two examples
// that build on a drawn history: "refund" and "spend it all". Each builds on 2
// histories at seed 5, and on 1 more at the seed of this run, which is 900.
//
//	fixed seed 5: refund         draws 0 and 1 at seed 5, then draw 2 at seed 900
//	fixed seed 5: spend it all   draws 0 and 1 at seed 6, then draw 2 at seed 901
//	fixed seed 5: generated      draws 0, 1 and 2 at seed 5
//	random seed: refund          draws 0, 1 and 2 at seed 900
//	random seed: spend it all    draws 0, 1 and 2 at seed 901
//	random seed: generated       draws 0, 1 and 2 at seed 900
//
// The first of them prints the run's seed, 900, and no other does. When draw 2
// at seed 901 breaks a law on Monday, its unit names seed 900 and draw 2, so
// "random seed: spend it all" can run it on Tuesday.
//
// The driver runs a pretend property that draws numbers, and finds each number
// in the streams that the generator draws without the runner. The plain Go
// version is TestUnitsInPlainGo.
//
// Limits: the builds that a failing base discards belong to TestChildFixtures,
// what a unit runs after its first failure to runner.shrink, and the histories
// of a determinism unit to runner.determinism.
package goracle

import (
	"context"
	"maps"
	"slices"
	"testing"
)

func expectedStreams(c streamCase) streamReport {
	run := streamRun{Units: map[string]streamUnit{}}
	campaign := func(kind string, seed uint64, random bool) {
		for k := range c.Built {
			name, bases, drawnBases := builtName(k), c.Bases, c.DrawnBases
			if bases == 0 {
				bases = 5
			}
			if own := c.Built[k]; own != nil {
				drawnBases = *own
			}
			var places []drawing
			for i := range bases + drawnBases {
				if i < bases {
					places = append(places, drawing{seed, random, k, i})
				} else {
					places = append(places, drawing{c.runSeed(), true, k, i})
				}
			}
			run.Units[kind+name] = c.expectedUnit(name, places)
			if len(run.SeedLines) == 0 && (random || drawnBases > 0) {
				run.SeedLines = []seedLine{{kind + name, c.seedAt(c.runSeed(), true, 0)}}
			}
		}
		var places []drawing
		for i := range c.Runs * c.Multiplier {
			places = append(places, drawing{seed, random, 0, i})
		}
		run.Units[kind+"generated"] = c.expectedUnit("generated", places)
		if len(run.SeedLines) == 0 && random {
			run.SeedLines = []seedLine{{kind + "generated", c.seedAt(c.runSeed(), true, 0)}}
		}
	}
	for _, seed := range c.FixedSeeds {
		campaign(fixedSeedUnit(seed), seed, false)
	}
	campaign("random seed: ", c.runSeed(), true)
	if c.Seed == nil {
		return streamReport{Runs: []streamRun{run, run}}
	}
	return streamReport{Runs: []streamRun{run}}
}

// A drawing is the draw at an index of the stream of constructed history k, in
// the campaign at a seed. random says that the seed is the run's.
type drawing struct {
	seed     uint64
	random   bool
	k, index int
}

// expectedUnit runs what these drawings give, up to the first that breaks the
// law. Its only smaller history passes.
func (c streamCase) expectedUnit(name string, drawings []drawing) (unit streamUnit) {
	built := name
	if name == "generated" {
		built = ""
	}
	for _, d := range drawings {
		ran := place{Seed: c.seedAt(d.seed, d.random, d.k), Draw: d.index, Built: built}
		unit.Ran = append(unit.Ran, ran)
		if c.breaks(drawnAt(d.seed+uint64(d.k), d.index)) {
			ran.Smaller = true
			unit.Ran = append(unit.Ran, ran)
			unit.Replay = selects(d.seed, d.index, "random seed: "+name)
			break
		}
	}
	return unit
}

// runSeed is the seed of a run that sets one.
func (c streamCase) runSeed() uint64 {
	if c.Seed == nil {
		return 0
	}
	return *c.Seed
}

var streamSituations = []situation[streamCase]{
	{"a history has its own number of drawn bases", func(c streamCase) bool {
		return c.anyBuilt(func(own *int) bool { return own != nil && *own > 0 && *own != c.DrawnBases })
	}, func(c streamCase) streamCase { c.DrawnBases, c.Built = 1, []*int{nil, new(4)}; return c }},
	{"a history drops the drawn bases", func(c streamCase) bool {
		return c.DrawnBases > 0 && c.anyBuilt(func(own *int) bool { return own != nil && *own == 0 })
	}, func(c streamCase) streamCase { c.DrawnBases, c.Built = 1, []*int{new(0), nil}; return c }},
	{"the number of bases is the default", func(c streamCase) bool { return c.Bases == 0 && len(c.Built) > 0 },
		func(c streamCase) streamCase { c.Bases, c.Built = 0, []*int{nil}; return c }},
	{"nothing is built", func(c streamCase) bool { return len(c.Built) == 0 },
		func(c streamCase) streamCase { c.Built = []*int{}; return c }},
	{"no seed is fixed", func(c streamCase) bool { return len(c.FixedSeeds) == 0 },
		func(c streamCase) streamCase { c.FixedSeeds = []uint64{}; return c }},
	{"two fixed seeds follow each other", func(c streamCase) bool { return len(c.FixedSeeds) > 1 && c.FixedSeeds[1] == c.FixedSeeds[0]+1 },
		func(c streamCase) streamCase { c.FixedSeeds = []uint64{1, 2}; return c }},
	{"a second constructed history follows the last seed", func(c streamCase) bool {
		return len(c.FixedSeeds) == 1 && c.FixedSeeds[0]+1 == 0 && len(c.Built) == 2
	}, func(c streamCase) streamCase {
		c.FixedSeeds, c.Built = []uint64{1<<64 - 1}, []*int{nil, nil}
		return c
	}},
	{"the run has a fixed seed", func(c streamCase) bool { return c.Seed != nil && len(c.FixedSeeds) > 0 && c.FixedSeeds[0] == *c.Seed },
		func(c streamCase) streamCase { c.Seed, c.FixedSeeds = new(uint64(7)), []uint64{7}; return c }},
	{"two runs draw their seed and their bases", func(c streamCase) bool { return c.Seed == nil && len(c.FixedSeeds) > 0 && c.DrawnBases > 0 },
		func(c streamCase) streamCase {
			c.Seed, c.FixedSeeds, c.DrawnBases, c.Built = nil, []uint64{1}, 2, []*int{nil}
			return c
		}},
	{"the multiplier leaves the bases alone", func(c streamCase) bool { return c.Multiplier > 1 && len(c.Built) > 0 },
		func(c streamCase) streamCase { c.Multiplier, c.Built = 3, []*int{nil}; return c }},
	{"a drawn history breaks the law", func(c streamCase) bool {
		return c.Seed != nil && c.firstFailure("random seed: generated") > 0
	}, func(c streamCase) streamCase {
		c.Seed, c.Runs, c.Breaks = new(uint64(7)), 5, drawnAt(7, 2).Number
		return c
	}},
	{"a drawn base breaks the law", func(c streamCase) bool {
		return c.Seed != nil && len(c.Built) == 2 && len(c.FixedSeeds) == 1 && c.Bases > 0 && c.firstFailure(fixedSeedUnit(c.FixedSeeds[0])+builtName(1)) >= c.Bases
	}, func(c streamCase) streamCase {
		c.Seed, c.FixedSeeds, c.Bases, c.DrawnBases, c.Built = new(uint64(7)), []uint64{1}, 9, 3, []*int{nil, nil}
		c.Breaks = drawnAt(8, 10).Number
		return c
	}},
}

func (c streamCase) anyBuilt(holds func(*int) bool) bool {
	for _, own := range c.Built {
		if holds(own) {
			return true
		}
	}
	return false
}

// firstFailure is the draw that fails first in a unit of a seeded run, or -1.
func (c streamCase) firstFailure(unit string) int {
	ran := expectedStreams(c).Runs[0].Units[unit]
	if ran.Replay == "" {
		return -1
	}
	return ran.Ran[len(ran.Ran)-1].Draw
}

func TestUnits(t *testing.T) {
	Run(t, Property[streamCase, Trace]{
		ID: "runner.units",
		Law: Law{
			Statement: "The unit of constructed history k at seed S builds on the first Bases draws of the generator at seed S + k, five by default, in order. " +
				"Then it builds on as many more as DrawnBases says, none by default, at the next places of the stream at R + k. R is the seed of the run. " +
				"A history's own DrawnBases replaces the property's. " +
				"The generated unit at seed S runs the first Runs draws at S. " +
				"Only Runs grows with the runs multiplier. " +
				"Each random unit does the same with R as its seed, so it runs the drawn bases of the fixed unit of its name at the same places. " +
				"A unit that passes runs exactly these, and one that fails runs them up to its first failure, then smaller ones. " +
				"The failure of a drawn base replays with seed R. " +
				"R is GORACLE_SEED, or a new seed in each run without it. " +
				"The property prints R once, in the first unit that uses it: the first random unit, or the first fixed one with drawn bases.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "Up to three fixed seeds and three constructed histories, 15 generated histories and 13 bases. Every failure breaks one law, and has one smaller history, which passes.",
		},
		Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#campaigns.constructedBases", "campaign.go#campaigns.build", "config.go#selectSeed"},
		Histories: Generated[streamCase]{
			Arbitrary:   anyStreamCase,
			FixedSeeds:  []uint64{1},
			Runs:        100,
			States:      statesOf(streamSituations),
			Constructed: constructedFrom(streamSituations),
		},
		Reached: reachedIn(streamSituations),
		Model:   func(c streamCase, _ Trace) Trace { return Trace{{"units", expectedStreams(c)}} },
		Driver: func(_ context.Context, c streamCase, observe Observe) error {
			report, err := streamsOf(t, c)
			if err == nil {
				observe("units", report)
			}
			return err
		},
		Check: Exact[streamCase],
		Calibrations: []Calibration[streamCase]{
			runsWrong("a unit skips its last history", "nothing is built", "random seed: generated", func(u *streamUnit) { u.Ran = u.Ran[1:] }),
			runsWrong("a unit goes on after it fails", "a drawn history breaks the law", "random seed: generated", func(u *streamUnit) {
				u.Ran = append(u.Ran, place{Seed: "7", Draw: 3})
			}),
			runsWrong("a drawn base comes from the fixed seed", "a drawn base breaks the law", "fixed seed 1: built 1", func(u *streamUnit) { u.Ran[9].Seed = "2" }),
			runsWrong("a drawn base starts its stream again", "a drawn base breaks the law", "fixed seed 1: built 1", func(u *streamUnit) { u.Ran[9].Draw = 0 }),
			runsWrong("a drawn base replays with the fixed seed", "a drawn base breaks the law", "fixed seed 1: built 1", func(u *streamUnit) {
				u.Replay = selects(1, 10, "random seed: built 1")
			}),
			reportsWrong("two units print the seed", "two runs draw their seed and their bases", func(r *streamReport) {
				r.Runs[0].SeedLines = append(r.Runs[0].SeedLines, seedLine{"random seed: generated", "the drawn seed + 0"})
			}),
			reportsWrong("a later unit prints the seed", "two runs draw their seed and their bases", func(r *streamReport) {
				r.Runs[0].SeedLines[0].Unit = "random seed: built 0"
			}),
			reportsWrong("two runs draw one seed", "two runs draw their seed and their bases", func(r *streamReport) { r.SameSeed = true }),
		},
	})
}

// runsWrong is a runner in which one unit of the first run does something else.
func runsWrong(name, history, unit string, change func(*streamUnit)) Calibration[streamCase] {
	return reportsWrong(name, history, func(r *streamReport) {
		ran := r.Runs[0].Units[unit]
		change(&ran)
		r.Runs[0].Units[unit] = ran
	})
}

func reportsWrong(name, history string, change func(*streamReport)) Calibration[streamCase] {
	return Calibration[streamCase]{
		Name: name, History: Constructed(history), Law: "units",
		Fault: Corrupt(func(trace Trace, _ streamCase) (Trace, bool) {
			report := trace[0].Value.(streamReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}

// An appendedCase is a pretend property, and one with one more constructed
// history at the end of its list.
type appendedCase struct {
	Listed   streamCase
	Appended *int // the DrawnBases of the one more, or nil
}

// An appendedReport compares what the two ran, without knowing what they should.
type appendedReport struct {
	// Listed are the units of the shorter list, as both properties ran them.
	Listed, Appended map[string]streamUnit
	// Idle are the units of the longer list that ran nothing.
	Idle []string
}

func appendedOf(t *testing.T, c appendedCase) (report appendedReport, err error) {
	listed, err := streamsOf(t, c.Listed)
	if err != nil {
		return report, err
	}
	c.Listed.Built = append(slices.Clone(c.Listed.Built), c.Appended)
	appended, err := streamsOf(t, c.Listed)
	if err != nil {
		return report, err
	}
	report = appendedReport{Listed: listed.Runs[0].Units, Appended: appended.Runs[0].Units}
	own := builtName(len(c.Listed.Built) - 1)
	units := []string{"random seed: " + own}
	for _, seed := range c.Listed.FixedSeeds {
		units = append(units, fixedSeedUnit(seed)+own)
	}
	for _, unit := range append(units, slices.Collect(maps.Keys(report.Listed))...) {
		if len(report.Appended[unit].Ran) == 0 {
			report.Idle = append(report.Idle, unit)
		}
	}
	for _, unit := range units {
		delete(report.Appended, unit)
	}
	return report, nil
}

func expectedAppended(got appendedReport) appendedReport {
	return appendedReport{Listed: got.Listed, Appended: got.Listed}
}

var appendedSituations = []situation[appendedCase]{
	{"the list was empty", func(c appendedCase) bool { return len(c.Listed.Built) == 0 },
		func(c appendedCase) appendedCase { c.Listed.Built = []*int{}; return c }},
	{"the list was not empty", func(c appendedCase) bool { return len(c.Listed.Built) > 0 },
		func(c appendedCase) appendedCase { c.Listed.Built = []*int{nil}; return c }},
	{"only the new one has drawn bases", func(c appendedCase) bool {
		return len(c.Listed.Built) > 0 && c.Listed.DrawnBases == 0 && c.Appended != nil && *c.Appended > 0 && !c.Listed.anyBuilt(func(own *int) bool { return own != nil })
	}, func(c appendedCase) appendedCase {
		c.Listed.DrawnBases, c.Listed.Built, c.Appended = 0, []*int{nil}, new(4)
		return c
	}},
	{"both run to the end", func(c appendedCase) bool { return c.Listed.Breaks == 0 && len(c.Listed.Built) > 0 },
		func(c appendedCase) appendedCase { c.Listed.Breaks, c.Listed.Built = 0, []*int{nil, new(1)}; return c }},
	{"a unit fails", func(c appendedCase) bool { return c.Listed.firstFailure("random seed: generated") > 0 },
		func(c appendedCase) appendedCase {
			c.Listed.Seed, c.Listed.Runs, c.Listed.Breaks = new(uint64(7)), 5, drawnAt(7, 2).Number
			return c
		}},
}

func TestAppended(t *testing.T) {
	Run(t, Property[appendedCase, Trace]{
		ID: "runner.appended",
		Law: Law{
			Statement: "Take two properties that are alike, but the second one has one more constructed history at the end of its list. " +
				"In a run with GORACLE_SEED, each unit of the first runs the same histories in the same order in both, at every fixed seed and at the run's. " +
				"The units of the new history run too.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "It compares two runs and does not know what they should have run, which runner.units checks. A run that draws its seed draws other histories each time, so it is left out.",
		},
		Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#campaigns.constructedBases"},
		Histories: Generated[appendedCase]{
			Arbitrary:   anyAppendedCase,
			FixedSeeds:  []uint64{1},
			Runs:        50,
			States:      statesOf(appendedSituations),
			Constructed: constructedFrom(appendedSituations),
		},
		Reached: reachedIn(appendedSituations),
		Model: func(_ appendedCase, trace Trace) Trace {
			return Trace{{"appended", expectedAppended(trace[0].Value.(appendedReport))}}
		},
		Driver: func(_ context.Context, c appendedCase, observe Observe) error {
			report, err := appendedOf(t, c)
			if err == nil {
				observe("appended", report)
			}
			return err
		},
		Check: Exact[appendedCase],
		Calibrations: []Calibration[appendedCase]{
			appendsWrong("the new history moves the drawn ones", "the list was empty", func(r *appendedReport) {
				r.Appended["random seed: generated"].Ran[0].Draw++
			}),
			appendsWrong("the new history does not run", "the list was not empty", func(r *appendedReport) { r.Idle = []string{"random seed: built 1"} }),
		},
	})
}

// appendsWrong is a runner that reports something else.
func appendsWrong(name, history string, change func(*appendedReport)) Calibration[appendedCase] {
	return Calibration[appendedCase]{
		Name: name, History: Constructed(history), Law: "appended",
		Fault: Corrupt(func(trace Trace, _ appendedCase) (Trace, bool) {
			report := trace[0].Value.(appendedReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}
