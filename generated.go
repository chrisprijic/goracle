package goracle

import (
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// campaigns is a generated property as Run registered it: what its units
// share.
type campaigns[H, P, E any] struct {
	*property[H, P, E]
	col *collection
	// runs is each campaign's count of generated draws, multiplier applied.
	runs int
	// bases is Generated.Bases, or five.
	bases int
	// first is the first fixed seed, or 0. Registration's builds, the
	// determinism units and calibration candidates draw at it.
	first uint64
	// runSeed selects the run seed and prints its line, once, when the
	// first unit that needs it asks.
	runSeed func() uint64
}

// stream is the generator of draw i of the stream seeded s. Each draw has
// its own, so a longer sample keeps a shorter one as its prefix. gen.Chain
// seeds its dependent draws the same way.
func stream(s uint64, i int) *rand.Rand { return rand.New(rand.NewPCG(s, uint64(i))) }

// generatedUnits checks a generated source in upstream's order
// (oracle-property.ts lines 2490 to 2668), then returns its units in
// generatedTests' order (lines 2903 to 2914): the campaign units of each
// fixed seed, then of the run seed, a unit per fixed history, the
// calibrations, then the determinism units.
func (p *property[H, P, E]) generatedUnits(col *collection) ([]unit, error) {
	g, id := p.grammar, p.spec.ID
	fail := func(format string, args ...any) ([]unit, error) {
		return nil, fmt.Errorf("%s: "+format, append([]any{id}, args...)...)
	}
	c := &campaigns[H, P, E]{property: p, col: col, bases: g.Bases}
	switch {
	case g.Bases < 0:
		return fail("Bases must be zero, which means five, or the number of bases each constructed history runs in a campaign; it is %d", g.Bases)
	case g.Bases == 0:
		c.bases = 5
	}
	if g.DrawnBases < 0 {
		return fail("DrawnBases must be a whole number of at least 0, the number of bases each constructed history draws from the run's random seed; it is %d", g.DrawnBases)
	}
	for k, b := range g.Constructed {
		if b.DrawnBases != nil && *b.DrawnBases < 0 {
			return fail("constructed history %q: DrawnBases must be a whole number of at least 0, the number of bases it draws from the run's random seed; it is %d", b.Name, *b.DrawnBases)
		}
		if c.drawn(k) > math.MaxInt-c.bases {
			return fail("constructed history %q: its bases and drawn bases do not fit in an int", b.Name)
		}
	}
	if g.Runs < 1 {
		return fail("Runs must be at least 1, each campaign's count of generated histories; it is %d. Set it, or use Enumerated to run only named histories", g.Runs)
	}
	var err error
	if c.runs, err = col.config.Runs(g.Runs); err != nil {
		return fail("%w", err)
	}
	named := make(map[string]bool)
	for _, b := range g.Constructed {
		for _, s := range b.Enters {
			named[s] = true
		}
	}
	var unconstructed []string
	for _, s := range g.States {
		if !named[s.Name] {
			unconstructed = append(unconstructed, s.Name)
		}
	}
	if len(unconstructed) > 0 {
		return fail("no constructed history enters %s. A required state needs a constructed history; a state that is only counted belongs in Measured.", strings.Join(unconstructed, ", "))
	}
	for _, b := range g.Constructed {
		undeclared := slices.DeleteFunc(slices.Clone(b.Enters), func(s string) bool { return p.declared == nil || p.declared[s] })
		if len(undeclared) > 0 {
			return fail("constructed history %q names undeclared states %s.", b.Name, strings.Join(undeclared, ", "))
		}
	}
	names := make([]string, len(g.Constructed))
	for k, b := range g.Constructed {
		names[k] = b.Name
	}
	fixedNames := make([]string, len(g.Fixed))
	for i, f := range g.Fixed {
		fixedNames[i] = f.Name
	}
	if slices.Contains(names, "generated") {
		return fail(`constructed history "generated" has the name of a campaign's generated unit, so two tests would share a name. Rename the constructed history.`)
	}
	if name, ok := twice(names); ok {
		return fail("two constructed histories are named %q, so two tests would share a name. Give each constructed history its own name.", name)
	}
	if name, ok := twice(fixedNames); ok {
		return fail("two fixed histories are named %q, so two tests would share a name. Give each fixed history its own name.", name)
	}
	untimed := &unitState{}
	for i, f := range g.Fixed {
		if _, err := p.takeBack(untimed, f.History); err != nil {
			return fail("fixed history %d (%q): %w", i, f.Name, err)
		}
	}
	if len(g.FixedSeeds) > 0 {
		c.first = g.FixedSeeds[0]
	}
	for k := range g.Constructed {
		if _, err := c.built(untimed, k, c.first, 0, 1); err != nil {
			return nil, err
		}
	}
	calibrations, err := p.calibrationUnits(col, c.pick, c.candidates)
	if err != nil {
		return nil, err
	}
	c.runSeed = sync.OnceValue(func() uint64 {
		var seed uint64
		if s := col.config.replay.Seed; s != nil {
			seed = *s
		} else {
			var b [8]byte
			crand.Read(b[:])
			seed = binary.LittleEndian.Uint64(b[:])
		}
		line, _ := json.Marshal(struct {
			Property string `json:"property"`
			Seed     uint64 `json:"seed"`
		}{id, seed})
		fmt.Printf("GORACLE_SEED %s\n", line)
		return seed
	})
	names = append(names, "generated")
	var units []unit
	for _, seed := range g.FixedSeeds {
		for k, name := range names {
			units = append(units, unit{raw: fmt.Sprintf("fixed seed %d: %s", seed, name), route: route.FixedSeed, run: func(t *testing.T, u *unitState) error {
				return c.campaign(t, u, name, k, seed, true)
			}})
		}
	}
	random := route.RandomSeed
	if col.config.fixedSeed {
		random = route.FixedSeed
	}
	for k, name := range names {
		units = append(units, unit{
			raw:   "random seed: " + name,
			route: random,
			run: func(t *testing.T, u *unitState) error {
				return c.campaign(t, u, name, k, c.runSeed(), false)
			},
			replay: func(t *testing.T, u *unitState) error { return c.replay(t, u, name, k) },
		})
	}
	for _, f := range g.Fixed {
		d := draw[H]{sample: sample[H]{value: f.History, data: true, name: "fixed history: " + f.Name}, enters: f.Enters, what: fmt.Sprintf("fixed history %q", f.Name)}
		units = append(units, unit{raw: d.name, route: route.FixedHistory, run: func(t *testing.T, u *unitState) error {
			if _, k, err := c.try(u, d); err != nil {
				u.accept(k, err)
				return col.rerunnable(t, err, p.saved(col, t, f.History, evidence.Token{Unit: d.name, Enters: f.Enters, Origin: "fixed " + f.Name}))
			}
			return nil
		}})
	}
	units = append(units, calibrations...)
	for _, f := range g.Fixed {
		s := sample[H]{value: f.History, data: true, name: "fixed history: " + f.Name}
		units = append(units, unit{raw: "determinism: " + s.name, route: route.Calibration, run: func(_ *testing.T, u *unitState) error {
			return p.determinism(u, []sample[H]{s})
		}})
	}
	for k, name := range names[:len(g.Constructed)] {
		units = append(units, unit{raw: "determinism: constructed history: " + name, route: route.Calibration, run: func(_ *testing.T, u *unitState) error {
			b, err := c.built(u, k, c.first, 0, 1)
			if err != nil {
				return err
			}
			b[0].name = "constructed history: " + name
			return p.determinism(u, []sample[H]{b[0].sample})
		}})
	}
	for i := range 3 {
		units = append(units, unit{raw: fmt.Sprintf("determinism: generated %d", i), route: route.Calibration, run: func(_ *testing.T, u *unitState) error {
			d, err := c.drawAt(u, c.first, i)
			if err != nil {
				return err
			}
			d.name = fmt.Sprintf("generated %d", i)
			return p.determinism(u, []sample[H]{d.sample})
		}})
	}
	return units, nil
}

// twice returns the first name that repeats an earlier one.
func twice(names []string) (string, bool) {
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			return name, true
		}
	}
	return "", false
}

// drawn is construction k's DrawnBases, or the source's.
func (c *campaigns[H, P, E]) drawn(k int) int {
	if d := c.grammar.Constructed[k].DrawnBases; d != nil {
		return *d
	}
	return c.grammar.DrawnBases
}

// takeBack checks a fixed or built history as data and rebuilds its shrink
// tree through the arbitrary, unless u's deadline has passed.
func (p *property[H, P, E]) takeBack(u *unitState, h H) (gen.Tree[H], error) {
	if _, err := data.EncodeTyped(h); err != nil {
		return gen.Tree[H]{}, dataError("history", err)
	}
	var tree gen.Tree[H]
	refused, err := callback(u, "take back", func() (err error) {
		tree, err = p.grammar.Arbitrary.TakeBack(h)
		return err
	})
	switch {
	case err != nil:
		return tree, err
	case errors.Is(refused, data.ErrLimit):
		return tree, refused
	case refused != nil:
		return tree, fmt.Errorf("the arbitrary cannot take it back, so its failures could not shrink: %w. Either the arbitrary cannot draw it, or it passes through a part that cannot map it back, such as gen.Map without an inverse or gen.Chain", refused)
	}
	return tree, nil
}
