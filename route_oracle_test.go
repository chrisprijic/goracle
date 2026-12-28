// goracle gaps breaks the code on purpose and looks which oracles notice. It
// must know where each failing history came from, since not every failure is as
// good as another. That is the route of a unit.
//
// Say a run has three failing units.
//
//	fixed seed 1: generated    fixed seed     It fails like that every time.
//	random seed: generated     random seed    The next run may miss it.
//	calibration: planted       calibration    It is about the oracle, not the code.
//
// Only the first is good evidence. A random unit is as good when somebody chose
// GORACLE_SEED, so its route is then "fixed seed" too.
//
// A property may also say how much more work changed code may do, such as 1.5
// times as much. That bound goes with the routes that judge the code, and never
// with a calibration.
//
// The driver runs a pretend property as goracle gaps does, and reads the
// evidence that each unit leaves: while each history runs, and at the end. The
// plain Go version is TestRouteInPlainGo.
//
// Limits: what goracle gaps makes of a route and of a bound belongs to the tests
// of cmd/goracle. The routes that another test runner registers belong to
// TestChildFixtures. The oracle skips when GORACLE_EVIDENCE_DIR is set.
package goracle

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// boundIn is what each ratio is in hundredths. In floating point, 1.15 times 100
// is a little less than 115, and 1.1 times 100 a little more than 110.
var boundIn = map[float64]uint64{0: 0, 1: 100, 1.1: 110, 1.15: 115, 1.5: 150}

func expectedRoutes(c routeCase) map[string]routedUnit {
	bound := boundIn[c.Ratio]
	random := map[string]string{nobody: "random seed", somebody: "fixed seed", notTheCommand: "fixed seed", theCommand: "random seed"}[c.Seed]
	report := map[string]routedUnit{}
	replayed, units := c.replayed(), 0
	if replayed != "" {
		random = "fixed history"
	}
	judges := func(name, route string) {
		if units++; replayed != "" && name != replayed || replayed == "" && units <= c.LeftOut {
			return
		}
		now := standing{route, bound}
		if route == "calibration" {
			now.Bound = 0
		}
		unit := routedUnit{During: []standing{now}, After: now}
		if c.Fails && route != "calibration" {
			unit.Broke = []string{route}
		}
		if name == "reach" && c.LeftOut == 0 {
			unit.During = nil // It counts what the cases entered, and runs only those that did not run.
		}
		report[name] = unit
	}

	if c.Listed {
		for i := range c.Fixed + 1 {
			judges(fmt.Sprint(i), "case")
		}
		judges("reach", "calibration")
		judges("calibration: planted", "calibration")
		judges("determinism", "calibration")
		return report
	}
	var campaigns, histories []string
	for i := range c.Built {
		campaigns = append(campaigns, builtName(i))
	}
	for i := range c.Fixed {
		histories = append(histories, fmt.Sprint("fixed history: ", i))
	}
	for i := range c.FixedSeeds {
		for _, name := range append(campaigns, "generated") {
			judges(fixedSeedUnit(uint64(i+1))+name, "fixed seed")
		}
	}
	for _, name := range append(campaigns, "generated") {
		judges("random seed: "+name, random)
	}
	for _, name := range histories {
		judges(name, "fixed history")
	}
	if c.Fixed > 0 {
		judges("calibration: planted", "calibration")
	}
	if c.Probes {
		judges(`calibration: probe pretend#even forced entered (state "even")`, "calibration")
		judges(`calibration: probe pretend#even forced not entered (state "even")`, "calibration")
	}
	for _, name := range campaigns {
		histories = append(histories, "constructed history: "+name)
	}
	for _, name := range append(histories, "generated 0", "generated 1", "generated 2") {
		judges("determinism: "+name, "calibration")
	}
	return report
}

var anyRouteCase = gen.Struct(
	gen.Field(func(c *routeCase) *bool { return &c.Listed }, gen.ConstantFrom(false, false, true)),
	gen.Field(func(c *routeCase) *int { return &c.FixedSeeds }, gen.Integer(0, 2)),
	gen.Field(func(c *routeCase) *int { return &c.Built }, gen.Integer(0, 2)),
	gen.Field(func(c *routeCase) *int { return &c.Fixed }, gen.Integer(0, 2)),
	gen.Field(func(c *routeCase) *bool { return &c.Probes }, gen.Bool()),
	gen.Field(func(c *routeCase) *float64 { return &c.Ratio }, gen.ConstantFrom(0, 1, 1.1, 1.15, 1.5)),
	gen.Field(func(c *routeCase) *string { return &c.Seed }, gen.ConstantFrom(nobody, somebody, theCommand, notTheCommand)),
	gen.Field(func(c *routeCase) *string { return &c.Replay }, gen.ConstantFrom("", "", "", "", aPath, aLongerPath, aToken)),
	gen.Field(func(c *routeCase) *bool { return &c.ReplaysBuilt }, gen.Bool()),
	gen.Field(func(c *routeCase) *int { return &c.DrawnBases }, gen.ConstantFrom(0, 0, 2)),
	gen.Field(func(c *routeCase) *bool { return &c.Fails }, gen.Bool()),
	gen.Field(func(c *routeCase) *int { return &c.LeftOut }, gen.ConstantFrom(0, 0, 1, 2)),
)

var routeSituations = []situation[routeCase]{
	routing("nobody chose the seed", func(c routeCase) bool { return !c.Listed && c.Replay == "" && c.Seed == nobody }, routeCase{Seed: nobody, FixedSeeds: 1, Built: 1}),
	routing("somebody chose the seed", func(c routeCase) bool { return !c.Listed && c.Replay == "" && c.Seed == somebody }, routeCase{Seed: somebody, FixedSeeds: 1, Built: 1}),
	routing("the goracle command drew the seed", func(c routeCase) bool { return !c.Listed && c.Replay == "" && c.Seed == theCommand }, routeCase{Seed: theCommand}),
	routing("a run replays a path", func(c routeCase) bool { return !c.Listed && c.Replay == aPath && c.Seed == somebody }, routeCase{Seed: somebody, Replay: aPath, Ratio: 1.5}),
	routing("a run replays a path of the goracle command", func(c routeCase) bool { return !c.Listed && c.Replay == aPath && c.Seed == theCommand }, routeCase{Seed: theCommand, Replay: aPath}),
	routing("a run replays a longer path of a built history", func(c routeCase) bool {
		return !c.Listed && c.Replay == aLongerPath && c.Built > 0 && c.ReplaysBuilt
	}, routeCase{Seed: nobody, Built: 1, Replay: aLongerPath, ReplaysBuilt: true}),
	routing("a fixed seed's unit draws bases from the random seed", func(c routeCase) bool {
		return !c.Listed && c.Replay == "" && c.FixedSeeds > 0 && c.Built > 0 && c.DrawnBases > 0
	}, routeCase{Seed: nobody, FixedSeeds: 1, Built: 1, DrawnBases: 2, Ratio: 1.1}),
	routing("somebody says that the command did not draw the seed", func(c routeCase) bool { return !c.Listed && c.Replay == "" && c.Seed == notTheCommand }, routeCase{Seed: notTheCommand}),
	routing("a run replays a saved history", func(c routeCase) bool { return !c.Listed && c.Replay == aToken }, routeCase{Seed: nobody, Replay: aToken}),
	routing("a run replays a saved case", func(c routeCase) bool { return c.Listed && c.Replay == aToken }, routeCase{Listed: true, Seed: nobody, Replay: aToken}),
	routing("a bounded property has every kind of unit", func(c routeCase) bool {
		return !c.Listed && c.Replay == "" && c.Ratio > 0 && c.FixedSeeds > 0 && c.Built > 0 && c.Fixed > 0 && c.Probes
	}, routeCase{Seed: nobody, FixedSeeds: 1, Built: 1, Fixed: 1, Probes: true, Ratio: 1.15}),
	routing("every history of a bounded property fails", func(c routeCase) bool { return !c.Listed && c.Replay == "" && c.Fails && c.Ratio > 0 && c.Fixed > 0 }, routeCase{Seed: nobody, FixedSeeds: 1, Fixed: 1, Ratio: 1.5, Fails: true}),
	routing("a bounded property lists its cases", func(c routeCase) bool { return c.Listed && c.Replay == "" && c.Ratio > 0 }, routeCase{Listed: true, Seed: nobody, Ratio: 1.5}),
	routing("the reach unit runs a case", func(c routeCase) bool { return c.Listed && c.Replay != aToken && c.LeftOut > 0 }, routeCase{Listed: true, Seed: nobody, LeftOut: 1, Ratio: 1.5}),
}

func routing(name string, holds func(routeCase) bool, c routeCase) situation[routeCase] {
	return situation[routeCase]{name: name, holds: holds, build: func(routeCase) routeCase { return c }}
}

func TestRoute(t *testing.T) {
	if os.Getenv(string(protocol.EvidenceDir)) != "" {
		t.Skip("a unit that keeps evidence cannot run another one that does; TestRouteInPlainGo can")
	}
	Run(t, Property[routeCase, Trace]{
		ID: "runner.route",
		Law: Law{
			Statement: "Each history runs under the route of its unit, and so do its evidence and its broken law. " +
				"A fixed-seed unit has the route fixed seed, also for bases that it draws from the random seed. A random unit has the route random seed, or fixed seed when GORACLE_SEED chose the seed, or fixed history when it replays a path or a saved history. " +
				"A seed that the goracle command drew does not count as chosen. " +
				"A fixed history has the route fixed history, and a listed case the route case. " +
				"Calibrations, those of probes too, the reach unit and determinism have the route calibration. " +
				"The bound that Work.Ratio sets is in the evidence of each unit whose route judges production, and in none whose route is calibration. A property without a bound has none.",
			Authority: "docs/reference.md#gap-reports",
			Limits:    "One property, with up to two of each kind of history. What goracle gaps makes of the evidence belongs to cmd/goracle, and the routes of a custom runner to TestChildFixtures.",
		},
		Owns: []string{"evidence.go#collection.runUnit", "generated.go#property.generatedUnits", "enumerated.go#property.enumeratedUnits", "enumerated.go#property.enumeratedReach", "register.go#property.selectReplay", "config.go#Config.Read"},
		Histories: Generated[routeCase]{
			Arbitrary:   anyRouteCase,
			FixedSeeds:  []uint64{1},
			Runs:        100,
			States:      statesOf(routeSituations),
			Constructed: constructedFrom(routeSituations),
		},
		Reached: reachedIn(routeSituations),
		Model:   func(c routeCase, _ Trace) Trace { return Trace{{"routes", expectedRoutes(c)}} },
		Driver: func(_ context.Context, c routeCase, observe Observe) error {
			report, err := routesOf(t, c)
			if err == nil {
				observe("routes", report)
			}
			return err
		},
		Check: Exact[routeCase],
		Calibrations: []Calibration[routeCase]{
			routesWrong("a random unit counts as fixed", "nobody chose the seed", "random seed: ", standing{Route: "fixed seed"}),
			routesWrong("a chosen seed counts as random", "somebody chose the seed", "random seed: ", standing{Route: "random seed"}),
			routesWrong("a drawn seed counts as chosen", "the goracle command drew the seed", "random seed: ", standing{Route: "fixed seed"}),
			routesWrong("a replay keeps the campaign's route", "a run replays a path", "random seed: ", standing{"fixed seed", 150}),
			routesWrong("a saved case is a fixed history", "a run replays a saved case", "0", standing{Route: "fixed history"}),
			routesWrong("a calibration judges the code", "a bounded property has every kind of unit", "calibration: ", standing{"case", 115}),
			routesWrong("a calibration has the bound", "a bounded property has every kind of unit", "calibration: ", standing{"calibration", 115}),
			routesWrong("a case has no bound", "a bounded property lists its cases", "0", standing{Route: "case"}),
		},
	})
}

// routesWrong is a runner that gives units of that name another route or bound.
func routesWrong(name, history, unit string, wrong standing) Calibration[routeCase] {
	return Calibration[routeCase]{
		Name: name, History: Constructed(history), Law: "routes",
		Fault: Corrupt(func(trace Trace, _ routeCase) (Trace, bool) {
			report := trace[0].Value.(map[string]routedUnit)
			for name, u := range report {
				if strings.HasPrefix(name, unit) {
					u.During, u.After = []standing{wrong}, wrong
					report[name] = u
				}
			}
			return trace, true
		}),
	}
}
