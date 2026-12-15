package goracle

import (
	"fmt"
	"reflect"
)

// property is a ResolvedProperty that passed the structural checks, with
// what the runner derives from it once.
type property[H, P, E any] struct {
	spec ResolvedProperty[H, P, E]
	// resolve is Resolve, or the identity when the history is its own plan.
	resolve func(H) P
	// Exactly one source is set.
	cases   *Enumerated[H]
	grammar *Generated[H]
	// declared maps each declared state to whether it is required. Nil is
	// an open domain, where any state may be reached.
	declared map[string]bool
	// probes are the probe-bound states in the order of their first
	// probe-bound declaration.
	probes []boundState
}

// boundState is a declared state bound to the probe of its last probe-bound
// declaration, and the clean histories that declaration binds for the
// probe's controls.
type boundState struct {
	name, probe string
	histories   ProbeHistories
}

// compile checks what TypeScript checks at compile time upstream, and
// Predict against the probe-bound states: the source's kind, the callbacks,
// the arbitrary, the builds and the calibrations' faults, then Predict.
func (p ResolvedProperty[H, P, E]) compile() (*property[H, P, E], error) {
	fail := func(format string, args ...any) (*property[H, P, E], error) {
		return nil, fmt.Errorf("%s: "+format, append([]any{p.ID}, args...)...)
	}
	var cases *Enumerated[H]
	var grammar *Generated[H]
	switch s := p.Histories.(type) {
	case Enumerated[H]:
		cases = &s
	case *Enumerated[H]:
		cases = s
	case Generated[H]:
		grammar = &s
	case *Generated[H]:
		grammar = s
	}
	switch {
	case cases == nil && grammar == nil:
		return fail("unknown history source %T", p.Histories)
	case p.Model == nil:
		return fail("Model is required")
	case p.Driver == nil:
		return fail("Driver is required")
	case p.Check == nil:
		return fail("Check is required")
	}
	c := &property[H, P, E]{spec: p, resolve: p.Resolve, cases: cases, grammar: grammar}
	if c.resolve == nil {
		identity, ok := any(func(h H) H { return h }).(func(H) P)
		if !ok {
			return fail("Resolve is required when the plan type %v is not the history type %v", reflect.TypeFor[P](), reflect.TypeFor[H]())
		}
		c.resolve = identity
	}
	for _, cal := range p.Calibrations {
		if cal.Fault.corrupt == nil && cal.Fault.driver == nil {
			return fail("calibration %q has no Fault; build one with Corrupt or Mutant", cal.Name)
		}
	}
	if grammar != nil {
		if reflect.ValueOf(grammar.Arbitrary).IsZero() {
			return fail("Generated.Arbitrary is the zero Arbitrary; build one with goracle/gen")
		}
		for _, b := range grammar.Constructed {
			if b.Build == nil {
				return fail("constructed history %q has no Build", b.Name)
			}
		}
	}
	if cases != nil {
		if p.Predict != nil {
			return fail("Predict needs probe-bound states, which only a generated source declares.")
		}
		c.declare(cases.States, cases.Measured)
	} else {
		c.bind(grammar.States, grammar.Measured)
		if (len(c.probes) > 0) != (p.Predict != nil) {
			return fail("a probe-bound state needs Predict, and Predict needs a probe-bound state. Declare the state as State{Name, Probe}.")
		}
	}
	return c, nil
}

// differences checks each calibration's Difference, which upstream checks
// after the source.
func (p ResolvedProperty[H, P, E]) differences() error {
	for _, cal := range p.Calibrations {
		if cal.Difference != nil && cal.Difference.MatchString("") {
			return fmt.Errorf("%s: calibration %q: Difference %q matches an empty difference, so it checks nothing", p.ID, cal.Name, cal.Difference)
		}
	}
	return nil
}

// declare closes the domain when either list is non-nil, even empty.
func (c *property[H, P, E]) declare(required, measured []string) {
	if required == nil && measured == nil {
		return
	}
	c.declared = make(map[string]bool)
	for _, name := range measured {
		c.declared[name] = false
	}
	for _, name := range required {
		c.declared[name] = true
	}
}

// bind declares a generated source's states as declare does and builds
// the probe-bound state table: a state keeps the slot of its first
// declaration with a Probe and takes the Probe and Histories of its last
// one, as upstream's Map keyed by state name does (oracle-property.ts line
// 2495).
func (c *property[H, P, E]) bind(required, measured []State) {
	if required != nil || measured != nil {
		c.declared = make(map[string]bool)
	}
	slot := make(map[string]int)
	for i, list := range [][]State{required, measured} {
		for _, s := range list {
			c.declared[s.Name] = c.declared[s.Name] || i == 0
			if s.Probe == "" {
				continue
			}
			if i, ok := slot[s.Name]; ok {
				c.probes[i] = boundState{s.Name, s.Probe, s.Histories}
				continue
			}
			slot[s.Name] = len(c.probes)
			c.probes = append(c.probes, boundState{s.Name, s.Probe, s.Histories})
		}
	}
}
