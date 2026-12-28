// A Timeout is a limit for each test of a property, and not for all of them
// together. A property runs many tests: each fixed history, each campaign, each
// calibration.
//
// Say a history takes 300 milliseconds, and the Timeout is one second.
//
//	fixed history: refund    // one history        → in time
//	fixed seed 1: generated  // five histories     → too late, during the fourth
//	determinism: refund      // the same one twice → in time, since its second starts now
//
// The unit waits for the fourth history to end, and starts no other. It names
// that one, with its Replay line.
//
// The driver runs every unit of a pretend property, each on synctest's clock,
// and the model counts the histories that each unit needs. The plain Go version
// is TestTimeoutInPlainGo.
//
// Limits: a driver that never returns, and the text of a failure that a shrink
// had found, belong to TestChildFixtures. How long a shrink may take belongs to
// runner.shrink.
package goracle

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

// A timedCase is a pretend property whose histories each take as long.
type timedCase struct {
	Timeout time.Duration
	Takes   time.Duration
	Runs    int  // the draws of a campaign, or the cases of a list
	Listed  bool // It lists its cases.
	// Alone says that each unit runs in a process of its own, as when go test
	// -run selects it.
	Alone bool
}

type timedUnit struct {
	Ran   int // how many histories the unit started
	Late  bool
	Names string // what the Replay line of a late unit selects, if it has one
}

func expectedTimes(c timedCase) map[string]timedUnit {
	histories := map[string]int{
		"fixed history: refund": 1, "determinism: fixed history: refund": 2,
		"determinism: constructed history: built": 2,
		"determinism: generated 0":                2, "determinism: generated 1": 2, "determinism: generated 2": 2,
		"calibration: a changed trace": 1, "calibration: a wrong driver": 2,
	}
	for _, seed := range []string{"fixed seed 1: ", "random seed: "} {
		histories[seed+"built"], histories[seed+"generated"] = timedBases+1, c.Runs // One base is drawn at the seed of the run.
	}
	if c.Listed {
		histories = map[string]int{"reach": 0, "determinism": 2 * c.Runs, "calibration: a changed trace": 1, "calibration: a wrong driver": 2}
		if c.Alone {
			histories["reach"] = c.Runs // No other unit ran the cases before.
		}
		for i := range c.Runs {
			histories[fmt.Sprint("case ", i)] = 1
		}
	}

	limit := c.Timeout
	if limit == 0 {
		limit = 2 * time.Minute
	}
	units := map[string]timedUnit{}
	for name, needs := range histories {
		var unit timedUnit
		for unit.Ran < needs && !unit.Late {
			unit.Ran++
			unit.Late = limit > 0 && time.Duration(unit.Ran)*c.Takes > limit
		}
		if seed, campaign, ok := strings.Cut(name, "seed"); unit.Late && ok {
			_, campaign, _ = strings.Cut(campaign, ": ")
			from := map[string]int{"fixed ": 1, "random ": timedSeed}[seed]
			if unit.Ran > timedBases && campaign == "built" {
				from = timedSeed
			}
			unit.Names = selects(from, unit.Ran-1, "random seed: "+campaign)
		}
		units[name] = unit
	}
	return units
}

const (
	timedBases = 2
	timedSeed  = 7
)

func timesOf(t *testing.T, c timedCase) (map[string]timedUnit, error) {
	ran := 0
	observing := func(value int) Driver[int] {
		return func(_ context.Context, _ int, observe Observe) error {
			ran++
			time.Sleep(c.Takes) // It does not look at its context.
			observe("value", value)
			return nil
		}
	}
	p := Property[int, Trace]{
		ID: "pretend", Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Histories: Generated[int]{
			Arbitrary: gen.Integer(0, 9), Runs: c.Runs, Bases: timedBases, DrawnBases: 1, FixedSeeds: []uint64{1},
			Fixed:       []FixedHistory[int]{{Name: "refund", History: 4}},
			Constructed: []ConstructedHistory[int]{{Name: "built", Build: itself[int]}},
		},
		Model:   func(int, Trace) Trace { return Trace{{"value", 1}} },
		Driver:  observing(1),
		Check:   Exact[int],
		Timeout: c.Timeout,
	}
	first := Fixed("refund")
	if c.Listed {
		first = At(0)
		list := Enumerated[int]{Measured: []string{"never"}}
		for i := range c.Runs {
			list.Cases = append(list.Cases, i)
		}
		p.Histories, p.Label = list, func(i int) string { return fmt.Sprint("case ", i) }
	}
	p.Calibrations = []Calibration[int]{
		{Name: "a changed trace", History: first, Law: "value", Fault: Corrupt(func(trace Trace, _ int) (Trace, bool) {
			trace[0].Value = 2
			return trace, true
		})},
		{Name: "a wrong driver", History: first, Law: "value", Fault: Mutant(observing(2))},
	}
	config, err := Config{}.Parse(map[string]string{"GORACLE_SEED": fmt.Sprint(timedSeed)})
	if err != nil {
		return nil, err
	}
	col := &collection{t: t, config: config}
	load := func() (*registration, error) {
		col.ids = map[string]string{}
		return p.collect(col, reflect.TypeOf(p))
	}
	loaded, err := load()
	if err != nil {
		return nil, err
	}

	units := map[string]timedUnit{}
	for i, u := range loaded.units {
		if c.Alone {
			if loaded, err = load(); err != nil {
				return nil, err
			}
			u = loaded.units[i]
		}
		var failure error
		ran = 0
		synctest.Test(t, func(t *testing.T) { failure = col.runUnit(t, loaded, u) })
		unit := timedUnit{Ran: ran, Late: errors.Is(failure, context.DeadlineExceeded)}
		if failure != nil && !unit.Late {
			return nil, failure
		}
		if unit.Late {
			if line := replayIn.FindStringSubmatch(failure.Error()); line != nil {
				unit.Names = selects(line[1], line[2], line[4])
			}
		}
		units[u.raw] = unit
	}
	return units, nil
}

var anyTimedCase = gen.Struct(
	gen.Field(func(c *timedCase) *time.Duration { return &c.Timeout }, gen.ConstantFrom(time.Second, 2*time.Second, 100*time.Millisecond, 0, NoTimeout, -time.Hour)),
	gen.Field(func(c *timedCase) *time.Duration { return &c.Takes }, gen.ConstantFrom(300*time.Millisecond, 700*time.Millisecond, 0, 50*time.Second, time.Hour)),
	gen.Field(func(c *timedCase) *int { return &c.Runs }, gen.Integer(1, 6)),
	gen.Field(func(c *timedCase) *bool { return &c.Listed }, gen.Bool()),
	gen.Field(func(c *timedCase) *bool { return &c.Alone }, gen.Bool()),
)

var timedSituations = []situation[timedCase]{
	timed("only a campaign is late", timedCase{Timeout: time.Second, Takes: 300 * time.Millisecond, Runs: 5}),
	timed("a drawn base is late", timedCase{Timeout: 2 * time.Second, Takes: 700 * time.Millisecond, Runs: 5}),
	timed("every history is late", timedCase{Timeout: 100 * time.Millisecond, Takes: 300 * time.Millisecond, Runs: 2}),
	timed("all units together take longer than the timeout", timedCase{Timeout: 2 * time.Second, Takes: 700 * time.Millisecond, Runs: 1}),
	timed("the default is two minutes", timedCase{Takes: 50 * time.Second, Runs: 3}),
	timed("there is no timeout", timedCase{Timeout: NoTimeout, Takes: time.Hour, Runs: 6}),
	timed("only the determinism of a list is late", timedCase{Timeout: time.Second, Takes: 300 * time.Millisecond, Runs: 2, Listed: true}),
	timed("the reach unit runs a list alone", timedCase{Timeout: time.Second, Takes: 300 * time.Millisecond, Runs: 5, Listed: true, Alone: true}),
}

func timed(name string, c timedCase) situation[timedCase] {
	return situation[timedCase]{name, func(other timedCase) bool { return other == c }, func(timedCase) timedCase { return c }}
}

func TestTimeout(t *testing.T) {
	Run(t, Property[timedCase, Trace]{
		ID: "runner.timeout",
		Law: Law{
			Statement: "A property's Timeout limits every unit that it registers, each on its own: fixed histories, campaigns, cases, reach, calibrations and determinism. " +
				"The limit is two minutes by default, and a negative one is none. " +
				"A unit that passes it fails, and starts no other history. A late campaign unit names the history that ran then by its Replay line, a drawn base at the seed of the run.",
			Authority: "docs/reference.md#what-gets-judged",
			Limits:    "Histories that all take equally long and ignore their context, on synctest's clock. A unit that ends at the very instant of its Timeout is left out.",
		},
		Owns: []string{"unit.go#unitState.run", "unit.go#unitState.expired", "unit.go#unitState.begin", "unit.go#unitState.end", "evidence.go#collection.runUnit"},
		Histories: Generated[timedCase]{
			Arbitrary:   anyTimedCase,
			FixedSeeds:  []uint64{1},
			Runs:        100,
			States:      statesOf(timedSituations),
			Constructed: constructedFrom(timedSituations),
		},
		Reached: reachedIn(timedSituations),
		Model:   func(c timedCase, _ Trace) Trace { return Trace{{"timeout", expectedTimes(c)}} },
		Driver: func(_ context.Context, c timedCase, observe Observe) error {
			units, err := timesOf(t, c)
			if err == nil {
				observe("timeout", units)
			}
			return err
		},
		Check: Exact[timedCase],
		Calibrations: []Calibration[timedCase]{
			timesWrong("a campaign has no limit", "only a campaign is late", "random seed: generated", timedUnit{Ran: 5}),
			timesWrong("a unit runs the rest", "only a campaign is late", "random seed: generated", timedUnit{5, true, selects(7, 4, "random seed: generated")}),
			timesWrong("it names the history before", "only a campaign is late", "fixed seed 1: generated", timedUnit{4, true, selects(1, 2, "random seed: generated")}),
			timesWrong("it names a drawn base at the fixed seed", "a drawn base is late", "fixed seed 1: built", timedUnit{3, true, selects(1, 2, "random seed: built")}),
			timesWrong("a calibration has no limit", "every history is late", "calibration: a wrong driver", timedUnit{Ran: 2}),
			timesWrong("all units share one limit", "all units together take longer than the timeout", "calibration: a wrong driver", timedUnit{Ran: 1, Late: true}),
			timesWrong("the default is no limit", "the default is two minutes", "random seed: generated", timedUnit{Ran: 3}),
			timesWrong("no timeout is the default", "there is no timeout", "random seed: generated", timedUnit{1, true, selects(7, 0, "random seed: generated")}),
			timesWrong("the reach unit has no limit", "the reach unit runs a list alone", "reach", timedUnit{Ran: 5}),
		},
	})
}

// timesWrong is a runner that reports something else of one unit.
func timesWrong(name, history, unit string, wrong timedUnit) Calibration[timedCase] {
	return Calibration[timedCase]{
		Name: name, History: Constructed(history), Law: "timeout",
		Fault: Corrupt(func(trace Trace, _ timedCase) (Trace, bool) {
			trace[0].Value.(map[string]timedUnit)[unit] = wrong
			return trace, true
		}),
	}
}
