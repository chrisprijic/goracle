package goracle

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/probe"
)

// A routeCase is a pretend property, and how its run got a seed.
type routeCase struct {
	Listed bool // It lists Fixed+1 cases, and has none of the next three.
	// FixedSeeds, Built and Fixed say how many of each it has.
	FixedSeeds, Built, Fixed int
	Probes                   bool // A probe tells one of its states.
	Ratio                    float64
	Seed                     string // who chose GORACLE_SEED
	DrawnBases               int    // of each built history, which it draws from the random seed
	Replay                   string // what the run replays, or "". A list of cases has no paths.
	ReplaysBuilt             bool   // It replays a built history, if there is one.
	Fails                    bool   // Every history breaks the law.
	// LeftOut is how many units do not run, from the first on, as when go test
	// -run selects later ones.
	LeftOut int
}

const (
	nobody     = "nobody"
	somebody   = "somebody"
	theCommand = "the goracle command"
	// notTheCommand is somebody who sets GORACLE_DRAWN_SEED to false.
	notTheCommand = "not the goracle command"

	aPath       = "0"
	aLongerPath = "0:0" // the first smaller history of the same draw
	aToken      = "a saved token"
)

// A standing is what a unit's evidence says about how to judge it.
type standing struct {
	Route string
	Bound uint64 // on its work, in hundredths, or 0
}

// A routedUnit is what the evidence of one unit says.
type routedUnit struct {
	During []standing // each one that some history ran under
	After  standing
	Broke  []string // the routes on which it reported a broken law
}

func (c routeCase) property(during func()) Property[int, Trace] {
	p := Property[int, Trace]{
		ID: "pretend", Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Work:  Work{Ratio: c.Ratio},
		Model: func(n int, _ Trace) Trace { return Trace{{"paid", n}} },
		Driver: func(ctx context.Context, n int, observe Observe) error {
			during()
			if c.Probes {
				probe.Report(ctx, "pretend#even", n%2 == 0)
			}
			if c.Fails {
				n = -1
			}
			observe("paid", n)
			return nil
		},
		Check: Exact[int],
	}
	planted := Calibration[int]{Name: "planted", Law: "paid", Fault: alwaysReports[int](-1)}
	if c.Listed {
		list := Enumerated[int]{Measured: []string{"even"}}
		for i := range c.Fixed + 1 {
			list.Cases = append(list.Cases, i)
		}
		planted.History = At(0)
		p.Histories, p.Calibrations = list, []Calibration[int]{planted}
		return p
	}
	source := Generated[int]{Arbitrary: gen.Integer(0, 9), Runs: 3, Bases: 2, DrawnBases: c.DrawnBases}
	for i := range c.FixedSeeds {
		source.FixedSeeds = append(source.FixedSeeds, uint64(i+1))
	}
	for i := range c.Built {
		source.Constructed = append(source.Constructed, ConstructedHistory[int]{Name: builtName(i), Build: itself[int]})
	}
	for i := range c.Fixed {
		source.Fixed = append(source.Fixed, FixedHistory[int]{Name: fmt.Sprint(i), History: i})
		planted.History = Fixed("0")
		p.Calibrations = []Calibration[int]{planted}
	}
	if c.Probes {
		source.Measured = []State{{Name: "even", Probe: "pretend#even"}}
		p.Predict = func(n int) map[string]bool { return map[string]bool{"even": n%2 == 0} }
	}
	p.Histories = source
	return p
}

// env has the variables of the run in the test of that name.
func (c routeCase) env(test string) (map[string]string, error) {
	env := map[string]string{}
	if c.Seed != nobody || c.replayed() != "" && c.Replay != aToken {
		env["ROUTE_SEED"] = "7"
	}
	switch c.Seed {
	case theCommand:
		env[string(protocol.DrawnSeed)] = "true"
	case notTheCommand:
		env[string(protocol.DrawnSeed)] = "false"
	}
	switch {
	case c.replayed() == "":
	case c.Replay != aToken:
		env["ROUTE_PATH"], env["ROUTE_PROPERTY"], env["ROUTE_UNIT"] = c.Replay, "pretend", c.replayed()
	default:
		token, err := evidence.Token{Version: evidence.TokenVersion, Test: test, Property: "pretend", Unit: c.replayed(), History: []byte("4"), Origin: "generated"}.Encode()
		env[string(protocol.Replay)] = token
		return env, err
	}
	return env, nil
}

// replayed is the only unit that runs, or "" when all do.
func (c routeCase) replayed() string {
	switch {
	case c.Replay == "", c.Listed && c.Replay != aToken:
		return ""
	case c.Listed:
		return "0"
	case c.ReplaysBuilt && c.Built > 0:
		return "random seed: " + builtName(0)
	}
	return "random seed: generated"
}

// readUnder reads the configuration from the process, without the variables of
// goracle and of the pretend property, and with env in their place.
func readUnder(c Config, env map[string]string) (RunConfig, error) {
	for _, variable := range os.Environ() {
		name, value, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, "GORACLE_") || strings.HasPrefix(name, "ROUTE_") {
			defer os.Setenv(name, value)
			os.Unsetenv(name)
		}
	}
	for name, value := range env {
		defer os.Unsetenv(name)
		os.Setenv(name, value)
	}
	return c.Read()
}

// routesOf runs the units of the property, and reads the evidence that they
// leave for goracle gaps.
func routesOf(t *testing.T, c routeCase) (map[string]routedUnit, error) {
	env, err := c.env(t.Name())
	if err != nil {
		return nil, err
	}
	config, err := readUnder(Config{EnvPrefix: "ROUTE", Registry: []string{"pretend"}}, env)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "routes")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	config.evidence = dir

	var during []standing
	var unread error
	p := c.property(func() {
		var active evidence.Record
		b, err := os.ReadFile(filepath.Join(dir, string(evidence.Active)+".json"))
		if err == nil {
			err = json.Unmarshal(b, &active)
		}
		if err != nil {
			unread = err
		}
		if now := (standing{string(active.Route), active.Ratio}); !slices.Contains(during, now) {
			during = append(during, now)
		}
	})
	col := &collection{t: t, config: config, ids: map[string]string{}}
	loaded, err := p.collect(col, reflect.TypeOf(p))
	if err != nil {
		return nil, err
	}
	report := map[string]routedUnit{}
	for i, u := range loaded.units {
		if u.run == nil || i < c.LeftOut && c.replayed() == "" {
			continue
		}
		during = nil
		// Most units fail when every history does, which is no matter here.
		_ = col.runUnit(new(testing.T), loaded, u)
		report[u.raw] = routedUnit{During: during}
	}
	units, _, err := evidence.Read(dir)
	if err != nil || unread != nil {
		return nil, cmp.Or(err, unread)
	}
	for _, u := range units {
		unit := report[u.Unit]
		unit.After = standing{string(u.Route), u.Ratio}
		for _, v := range u.Verdicts {
			unit.Broke = append(unit.Broke, string(v.Route))
		}
		report[u.Unit] = unit
	}
	return report, nil
}
