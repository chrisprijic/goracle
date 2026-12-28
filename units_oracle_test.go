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
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
)

func expectedStreams(c streamCase) streamReport {
	run := streamRun{Units: map[string]streamUnit{}}
	units := 0
	// add adds a unit whose first bases draws are at the campaign's seed, and the
	// others at the run's.
	add := func(kind, built string, seed uint64, random bool, k, bases, draws int) {
		if units++; units <= c.LeftOut {
			return
		}
		name := cmp.Or(built, "generated")
		var unit streamUnit
		for i := range draws {
			seed, random := seed, random
			if i >= bases {
				seed, random = c.runSeed(), true
			}
			from := place{Seed: c.seedAt(seed, random, k), Draw: i, Built: built}
			unit.Ran = append(unit.Ran, from)
			if c.breaks(from) {
				// Its Replay line runs one history, itself or its only smaller one.
				failed, path := from, fmt.Sprint(i)
				from.Smaller = true
				unit.Ran = append(unit.Ran, from)
				if c.breaks(from) {
					failed, path = from, path+":0"
				}
				unit.Again, unit.Prints = []place{failed}, []string{c.seedAt(seed, random, 0)}
				unit.Replay = selects(c.seedAt(seed, random, 0), path, "random seed: "+name)
				break
			}
		}
		run.Units[kind+name] = unit
		if len(run.SeedLines) == 0 && (random || draws > bases) {
			run.SeedLines = []seedLine{{kind + name, c.seedAt(c.runSeed(), true, 0)}}
		}
	}
	campaign := func(kind string, seed uint64, random bool) {
		for k, own := range c.Built {
			bases, drawnBases := cmp.Or(c.Bases, 5), c.DrawnBases
			if own != nil {
				drawnBases = *own
			}
			add(kind, builtName(k), seed, random, k, bases, bases+drawnBases)
		}
		runs := c.Runs * c.Multiplier
		add(kind, "", seed, random, 0, runs, runs)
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
		func(c streamCase) streamCase { c.LeftOut, c.Built = 0, []*int{}; return c }},
	{"no seed is fixed", func(c streamCase) bool { return len(c.FixedSeeds) == 0 },
		func(c streamCase) streamCase { c.FixedSeeds = []uint64{}; return c }},
	{"two fixed seeds follow each other", func(c streamCase) bool { return len(c.FixedSeeds) > 1 && c.FixedSeeds[1] == c.FixedSeeds[0]+1 },
		func(c streamCase) streamCase { c.FixedSeeds = []uint64{1, 2}; return c }},
	{"a second constructed history follows the last seed", func(c streamCase) bool {
		return len(c.FixedSeeds) == 1 && c.FixedSeeds[0]+1 == 0 && len(c.Built) == 2
	}, func(c streamCase) streamCase {
		c.FixedSeeds, c.Built = []uint64{math.MaxUint64}, []*int{nil, nil}
		return c
	}},
	{"the run has a fixed seed", func(c streamCase) bool { return c.Seed != nil && len(c.FixedSeeds) > 0 && c.FixedSeeds[0] == *c.Seed },
		func(c streamCase) streamCase { c.Seed, c.FixedSeeds = new(uint64(7)), []uint64{7}; return c }},
	{"two runs draw their seed and their bases", func(c streamCase) bool { return c.Seed == nil && len(c.FixedSeeds) > 0 && c.DrawnBases > 0 },
		func(c streamCase) streamCase {
			c.LeftOut, c.Seed, c.FixedSeeds, c.DrawnBases, c.Built = 0, nil, []uint64{1}, 2, []*int{nil}
			return c
		}},
	{"the multiplier leaves the bases alone", func(c streamCase) bool { return c.Multiplier > 1 && len(c.Built) > 0 },
		func(c streamCase) streamCase { c.Multiplier, c.Built = 3, []*int{nil}; return c }},
	{"the first unit that would print the seed is left out", func(c streamCase) bool {
		all := c
		all.LeftOut = 0
		return c.LeftOut > 0 && c.firstToPrint() != "" && c.firstToPrint() != all.firstToPrint()
	}, func(c streamCase) streamCase {
		c.LeftOut, c.Seed, c.FixedSeeds, c.DrawnBases, c.Built = 1, nil, []uint64{1, 2}, 1, []*int{nil}
		return c
	}},
	{"a drawn history breaks the law", func(c streamCase) bool { return c.firstFailure("random seed: generated") > 0 },
		func(c streamCase) streamCase {
			c.LeftOut, c.Seed, c.Runs = 0, new(uint64(7)), 5
			return c.breakingAt("random seed: generated", 2)
		}},
	{"a drawn base breaks the law", func(c streamCase) bool { return c.Seed != nil && c.drawnBaseBreaks() },
		func(c streamCase) streamCase {
			if c.Seed == nil || *c.Seed == 1 {
				c.Seed = new(uint64(7))
			}
			return c.withBrokenDrawnBase()
		}},
	{"a drawn base breaks the law in a run without a seed", func(c streamCase) bool { return c.Seed == nil && c.drawnBaseBreaks() },
		func(c streamCase) streamCase { c.Seed = nil; return c.withBrokenDrawnBase() }},
}

func (c streamCase) anyBuilt(holds func(*int) bool) bool { return slices.ContainsFunc(c.Built, holds) }

func (c streamCase) firstToPrint() string {
	if lines := expectedStreams(c).Runs[0].SeedLines; len(lines) > 0 {
		return lines[0].Unit
	}
	return ""
}

// firstFailure is the draw that fails first in a unit, or -1.
func (c streamCase) firstFailure(unit string) int {
	if again := expectedStreams(c).Runs[0].Units[unit].Again; len(again) > 0 {
		return again[0].Draw
	}
	return -1
}

// breakingAt lets that draw of a unit fail first.
func (c streamCase) breakingAt(unit string, draw int) streamCase {
	for c.Breaks = 1; c.firstFailure(unit) != draw; c.Breaks++ {
	}
	return c
}

const secondAtSeedOne = "fixed seed 1: built 1"

func (c streamCase) drawnBaseBreaks() bool {
	return c.Bases > 0 && c.firstFailure(secondAtSeedOne) >= c.Bases
}

func (c streamCase) withBrokenDrawnBase() streamCase {
	c.LeftOut, c.FixedSeeds, c.Bases, c.DrawnBases, c.Built = 0, []uint64{1}, 9, 3, []*int{nil, nil}
	return c.breakingAt(secondAtSeedOne, 10)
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
				"The Replay line of a failure runs that history alone, in the random unit of the same name, and the one of a drawn base has seed R. " +
				"R is GORACLE_SEED, or a new seed in each run without it. " +
				"The property prints R once, in the first unit that uses it: the first random unit, or the first fixed one with drawn bases. No other test prints it. A Replay line prints its seed once too.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "Up to three fixed seeds and three constructed histories, 15 generated histories and 13 bases, and one calibration. Every failure breaks one law, and has one smaller history, which passes.",
		},
		Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#campaigns.constructedBases", "campaign.go#campaigns.built", "campaign.go#campaigns.build", "campaign.go#campaigns.drawAt",
			"campaign.go#campaigns.replay", "generated.go#property.generatedUnits", "generated.go#campaigns.drawn", "generated.go#stream", "config.go#selectSeed"},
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
			runsWrong("a drawn base comes from the fixed seed", "a drawn base breaks the law", secondAtSeedOne, func(u *streamUnit) { u.Ran[9].Seed = "2" }),
			runsWrong("a drawn base starts its stream again", "a drawn base breaks the law", secondAtSeedOne, func(u *streamUnit) { u.Ran[9].Draw = 0 }),
			runsWrong("a drawn base replays with the fixed seed", "a drawn base breaks the law", secondAtSeedOne, func(u *streamUnit) {
				u.Replay = selects(1, 10, "random seed: built 1")
			}),
			runsWrong("a Replay line runs another history", "a drawn base breaks the law", secondAtSeedOne, func(u *streamUnit) { u.Again[0].Draw = 0 }),
			runsWrong("a Replay line passes", "a drawn base breaks the law in a run without a seed", secondAtSeedOne, func(u *streamUnit) { u.Again = nil }),
			runsWrong("a Replay line prints no seed", "a drawn base breaks the law", secondAtSeedOne, func(u *streamUnit) { u.Prints = nil }),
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
	for _, unit := range append(units, slices.Sorted(maps.Keys(report.Listed))...) {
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
			c.Listed.Runs = 5
			c.Listed = c.Listed.breakingAt("random seed: generated", 2)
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
		Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#campaigns.constructedBases", "campaign.go#campaigns.built"},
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
