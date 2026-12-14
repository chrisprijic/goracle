package goracle

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
)

type unit[H, V any] struct {
	name  string
	route Route
	seed  uint64
	run   func(*campaign[H, V]) example[H]
}

func (p Property[H, V]) units(config RunConfig) ([]unit[H, V], error) {
	var units []unit[H, V]
	seed := rand.Uint64()
	if config.Seed != nil {
		seed = *config.Seed
	}
	selected := config.Path != ""
	index := 0
	if selected {
		n, err := strconv.Atoi(strings.Split(config.Path, ":")[0])
		if err != nil {
			return nil, err
		}
		index = n
		if p.Generate != nil && config.Unit == "" {
			return nil, fmt.Errorf("generated replay PATH requires UNIT")
		}
		if p.Generate == nil && config.Unit != "" {
			return nil, fmt.Errorf("enumerated replay takes no UNIT")
		}
	}
	seen := map[int]map[string]int{}
	for i, fixed := range p.Cases {
		route := evidence.Case
		if p.Generate != nil {
			route = evidence.FixedHistory
		}
		if selected && (p.Generate != nil || i != index) {
			continue
		}
		name := string(route) + ": " + fixed.Name
		units = append(units, unit[H, V]{name, route, seed, func(c *campaign[H, V]) example[H] {
			e := c.inspect(example[H]{name: fixed.Name, history: fixed.History, enters: fixed.Enters}, false)
			if p.Generate == nil {
				seen[i] = c.reach
			}
			if p.Generate != nil && !selected && p.Shrink != nil && e.failure != nil {
				e = c.reduce(e, nil, Construction[H]{}, nil)
			}
			return e
		}})
	}
	if p.Generate != nil {
		runs, err := config.Runs(p.Runs)
		if err != nil {
			return nil, err
		}
		add := func(s uint64, route Route) {
			prefix := "random seed: "
			if route == FixedSeedRoute {
				prefix = fmt.Sprintf("fixed seed %d: ", s)
			}
			for i := 0; i <= len(p.Constructed); i++ {
				build := Construction[H]{}
				name, n := prefix+"generated", runs
				if i < len(p.Constructed) {
					build = p.Constructed[i]
					name = prefix + build.Name
					n = p.Bases
					if n == 0 {
						n = 5
					}
					drawn := p.DrawnBases
					if build.DrawnBases != nil {
						drawn = *build.DrawnBases
					}
					n += drawn
				}
				if selected && name != config.Unit {
					continue
				}
				units = append(units, unit[H, V]{name, route, s, func(c *campaign[H, V]) example[H] {
					return c.generate(s, seed, build, n, config.Path)
				}})
			}
		}
		for _, s := range p.Seeds {
			if !selected || s == seed {
				add(s, FixedSeedRoute)
			}
		}
		add(seed, RandomSeedRoute)
		if !selected && config.fixed != nil {
			for i := range units {
				if units[i].route == RandomSeedRoute {
					units[i].route = FixedSeedRoute
				}
			}
		}
	}
	if selected {
		if len(units) != 1 {
			return nil, fmt.Errorf("replay selected %d units for %s at %q", len(units), p.ID, config.Unit)
		}
		if config.Calibration != "" {
			var selected *Calibration[H, V]
			for _, cal := range p.Calibrations {
				if cal.Name == config.Calibration {
					selected = &cal
					break
				}
			}
			if selected == nil {
				return nil, fmt.Errorf("unknown calibration %q", config.Calibration)
			}
			run := units[0].run
			units[0].run = func(c *campaign[H, V]) example[H] { c.cal = selected; return run(c) }
		}
		units[0].route = FixedHistoryRoute
		return units, nil
	}
	if p.Generate == nil && len(p.States)+len(p.Measured) > 0 {
		units = append(units, unit[H, V]{"reach", CalibrationRoute, 0, func(c *campaign[H, V]) example[H] {
			for i, h := range p.Cases {
				if prior, ok := seen[i]; ok {
					for state, n := range prior {
						c.reach[state] += n
					}
					continue
				}
				e := c.inspect(example[H]{name: h.Name, history: h.History, enters: h.Enters}, false)
				if e.failure != nil && e.failure.Kind == ReachError {
					return e
				}
			}
			for _, s := range p.States {
				if c.reach[s] == 0 {
					return example[H]{name: "enumerated", failure: failure(ReachError, "no history entered %q", s)}
				}
			}
			return example[H]{}
		}})
	}
	for _, cal := range p.Calibrations {
		units = append(units, p.control(cal.Name, func(t *testing.T) *Failure { return p.calibrate(t, cal) }))
	}
	for _, state := range p.probeStates() {
		for _, entered := range []bool{true, false} {
			name := fmt.Sprintf("probe %s forced %t", state, !entered)
			units = append(units, p.control(name, func(t *testing.T) *Failure { return p.probeControl(t, state, entered) }))
		}
	}
	units = append(units, p.determinism()...)
	return units, nil
}

func (p Property[H, V]) control(name string, f func(*testing.T) *Failure) unit[H, V] {
	return unit[H, V]{"calibration: " + name, CalibrationRoute, 0, func(c *campaign[H, V]) example[H] { return example[H]{name: name, failure: f(c.t)} }}
}

func (p Property[H, V]) firstSeed() uint64 {
	if len(p.Seeds) > 0 {
		return p.Seeds[0]
	}
	return 0
}

func (p Property[H, V]) determinism() []unit[H, V] {
	p.recordOnly = true
	check := func(t *testing.T, e example[H]) *Failure {
		c := p.campaign(t)
		got := c.inspect(e, true)
		if got.failure != nil && got.failure.Law == "bounded clock" {
			return nil
		}
		return got.failure
	}
	if p.Generate == nil {
		return []unit[H, V]{p.control("determinism", func(t *testing.T) *Failure {
			for i := 0; i < len(p.Cases); i += (len(p.Cases) + 7) / 8 {
				if f := check(t, example[H]{history: p.Cases[i].History}); f != nil {
					return f
				}
			}
			return nil
		})}
	}
	var out []unit[H, V]
	for _, h := range p.Cases {
		out = append(out, p.control("determinism: fixed history: "+h.Name, func(t *testing.T) *Failure { return check(t, example[H]{history: h.History}) }))
	}
	for _, b := range p.Constructed {
		out = append(out, p.control("determinism: constructed history: "+b.Name, func(t *testing.T) *Failure {
			return check(t, p.draw(&Tape{source: stream(p.firstSeed(), b.Name)}, b))
		}))
	}
	for i := range 3 {
		out = append(out, p.control(fmt.Sprintf("determinism: generated %d", i), func(t *testing.T) *Failure {
			src := stream(p.firstSeed(), "")
			var h example[H]
			for range i + 1 {
				h = p.draw(&Tape{source: src}, Construction[H]{})
			}
			return check(t, h)
		}))
	}
	return out
}
