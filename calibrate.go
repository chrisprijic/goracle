package goracle

import (
	"cmp"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/route"
)

// calibration is one calibration unit: an authored Calibration, or a
// probe control, whose fault is the property's own driver with its
// probe's answer forced.
type calibration[P any] struct {
	Calibration[P]
	forced *forcedProbe
}

// forcedProbe is a probe control's forced answer for the probe of state:
// the probe counts as reached, and as entered exactly when entered is set.
type forcedProbe struct {
	probe, state string
	entered      bool
}

// premise is the history a bound calibration runs: its name in messages,
// the states its clean run must enter, and how to get a fresh copy of it.
type premise[H any] struct {
	name   string
	enters []string
	build  func(u *unitState) (sample[H], error)
}

// calibrationUnits checks the calibrations in upstream's order
// (oracle-property.ts lines 2116 to 2201) and returns a unit per
// calibration, named "calibration: <name>": the authored ones, then the
// probe controls. pick resolves a bound calibration's selector to its
// premise at registration. An unbound one searches what candidates lists
// when its unit runs. A collect-only run prints no warning about unbound
// calibrations, as upstream's prints none (oracle-property.ts line 2183).
func (p *property[H, P, E]) calibrationUnits(col *collection, pick func(sel Selector, calibration string) (premise[H], error), candidates func(*unitState) ([]sample[H], error)) ([]unit, error) {
	controls, err := p.controls()
	if err != nil {
		return nil, err
	}
	if err := p.spec.differences(); err != nil {
		return nil, err
	}
	var cals []calibration[P]
	for _, cal := range p.spec.Calibrations {
		cals = append(cals, calibration[P]{Calibration: cal})
	}
	cals = append(cals, controls...)
	var searching []string
	for _, cal := range cals {
		if cal.History.kind == unbound {
			searching = append(searching, `"`+cal.Name+`"`)
		}
	}
	if len(searching) > 0 && col.config.manifest == "" {
		if _, warned := warnedSearch.LoadOrStore(p.spec.ID, true); !warned {
			fmt.Fprintf(os.Stderr, "%s: calibrations %s have no history binding; using transitional candidate search. Bind their histories before search is removed.\n", p.spec.ID, strings.Join(searching, ", "))
		}
	}
	var units []unit
	for _, cal := range cals {
		run := func(_ *testing.T, u *unitState) error { return p.search(u, cal, candidates) }
		if cal.History.kind != unbound {
			pr, err := pick(cal.History, cal.Name)
			if err != nil {
				return nil, fmt.Errorf("%s: calibration history selector for %q: %w", p.spec.ID, cal.Name, err)
			}
			run = func(_ *testing.T, u *unitState) error { return p.bound(u, cal, pr) }
		}
		units = append(units, unit{raw: "calibration: " + cal.Name, route: route.Calibration, run: run})
	}
	return units, nil
}

// controls are the two probe controls of each probe-bound state, in table
// order (oracle-property.ts lines 2116 to 2167). "forced entered" runs the
// NotEntered history with the probe forced entered, and "forced not
// entered" runs the Entered history forced not entered. Each passes when
// the check reports law "reach agreement". With zero Histories both
// search. Otherwise NotEntered is required, and a zero Entered selects the
// one construction that names the state.
func (p *property[H, P, E]) controls() ([]calibration[P], error) {
	if p.grammar == nil {
		return nil, nil
	}
	fail := func(state, format string, args ...any) ([]calibration[P], error) {
		return nil, fmt.Errorf("%s: calibration history selector for probe state %q: "+format, append([]any{p.spec.ID, state}, args...)...)
	}
	for _, s := range slices.Concat(p.grammar.States, p.grammar.Measured) {
		if s.Probe == "" && s.Histories != (ProbeHistories{}) {
			return fail(s.Name, "the declaration binds Histories but no Probe to force.")
		}
	}
	var cals []calibration[P]
	for _, b := range p.probes {
		h := b.histories
		if h != (ProbeHistories{}) && h.NotEntered.kind == unbound {
			return fail(b.name, "supply NotEntered explicitly.")
		}
		if h != (ProbeHistories{}) && h.Entered.kind == unbound {
			var entering []string
			for _, c := range p.grammar.Constructed {
				if slices.Contains(c.Enters, b.name) {
					entering = append(entering, c.Name)
				}
			}
			if len(entering) != 1 {
				return fail(b.name, "expected one construction entering it (found %d); add one or select Entered explicitly.", len(entering))
			}
			h.Entered = Constructed(entering[0])
		}
		for _, entered := range []bool{true, false} {
			polarity, history := "not entered", h.Entered
			if entered {
				polarity, history = "entered", h.NotEntered
			}
			cals = append(cals, calibration[P]{
				Calibration: Calibration[P]{
					Name:    fmt.Sprintf(`probe %s forced %s (state "%s")`, b.probe, polarity, b.name),
					Law:     "reach agreement",
					History: history,
					Fault:   Mutant(p.spec.Driver),
				},
				forced: &forcedProbe{probe: b.probe, state: b.name, entered: entered},
			})
		}
	}
	return cals, nil
}

// warnedSearch holds each property ID whose unbound calibrations a
// warning named, so a property warns once per process, as upstream does
// (oracle-property.ts line 2180).
var warnedSearch sync.Map

// bound runs cal on its premise pr, as upstream's runBoundCalibration does
// (oracle-property.ts lines 1992 to 2098). The clean run must record
// without a driver error or a clock overrun, pass, and enter pr's states,
// and a probe control's clean run must answer its probe the other way.
// Then the fault must apply, and the check must reject it under cal's law.
func (p *property[H, P, E]) bound(u *unitState, cal calibration[P], pr premise[H]) error {
	fail := func(reason string, err error) error {
		if err == nil {
			return fmt.Errorf("%s: calibration %q on %s: %s", p.spec.ID, cal.Name, pr.name, reason)
		}
		return fmt.Errorf("%s: calibration %q on %s: %s: %w", p.spec.ID, cal.Name, pr.name, reason, err)
	}
	s, err := pr.build(u)
	var plan P
	if err == nil {
		s.name = pr.name
		plan, err = p.plan(u, s)
	}
	if err != nil {
		return fail("selected clean run failed while building or resolving", err)
	}
	rec := record(u, p.spec.Driver, plan, nil, s.describe)
	if err := cmp.Or(rec.err, rec.driverErr); err != nil {
		return fail("selected clean run failed", err)
	}
	if rec.cut != nil {
		return fail("selected clean run failed", &ClockError{MaxTime: rec.cut.budget})
	}
	clean := p.judge(u, plan, rec)
	if _, err := p.decide(clean, s); err != nil {
		return fail("selected clean run failed", err)
	}
	if missing := slices.DeleteFunc(slices.Clone(pr.enters), func(s string) bool { return slices.Contains(clean.reached, s) }); len(missing) > 0 {
		return fail("selected history did not enter "+strings.Join(missing, ", "), nil)
	}
	if f := cal.forced; f != nil && slices.Contains(clean.reached, f.state) == f.entered {
		return fail("selected history did not enter the required opposite clean probe premise", nil)
	}
	var v *Violation
	if cal.Fault.corrupt != nil {
		got, ok, err := corrupt(u, cal.Fault.corrupt, plan, rec.trace)
		switch {
		case err != nil:
			return fail("selected corruption failed", err)
		case !ok:
			return fail("selected corruption did not apply", nil)
		}
		if v, err = p.judgeCorruption(u, plan, got, rec.probes); err != nil {
			return fail("selected mutant judgment failed", err)
		}
	} else {
		s, err := pr.build(u)
		if err != nil {
			return fail("selected mutant run failed", err)
		}
		s.name = pr.name
		j := p.exec(u, s, cal.Fault.driver, cal.forced)
		if j.err != nil {
			return fail("selected mutant run failed", j.err)
		}
		v = j.verdict
	}
	if !cal.rejects(v) {
		return fail(fmt.Sprintf("but the check %s. It must report %s.", cal.outcome(v), cal.owed()), nil)
	}
	return nil
}

// search runs cal on the first candidate that can be its premise, as
// upstream's transitional search does (oracle-property.ts lines 2203 to
// 2267). A candidate qualifies when the property's driver records it
// without an error and the check passes it. A corruption applies before
// that test, and the first qualifying candidate it applies to decides. A
// mutant moves on past a candidate where the check passes it, and the
// first rejection passes. A build, resolve, recording or judgment error
// fails the unit.
func (p *property[H, P, E]) search(u *unitState, cal calibration[P], candidates func(*unitState) ([]sample[H], error)) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%s: calibration %q"+format, append([]any{p.spec.ID, cal.Name}, args...)...)
	}
	list, err := candidates(u)
	if err != nil {
		return fail(": %w", err)
	}
	var notes []string
	for _, s := range list {
		plan, err := p.plan(u, s)
		if err != nil {
			return fail(" on %q: %w", s.name, err)
		}
		rec := record(u, p.spec.Driver, plan, nil, s.describe)
		if rec.err != nil {
			return fail(" on %q: %w", s.name, rec.err)
		}
		var got Trace
		if cal.Fault.corrupt != nil {
			var applies bool
			if got, applies, err = corrupt(u, cal.Fault.corrupt, plan, rec.trace); err != nil {
				return fail(" on %q: %w", s.name, err)
			}
			if !applies {
				continue
			}
		}
		if rec.driverErr != nil || rec.cut != nil {
			continue
		}
		clean := p.judge(u, plan, rec)
		if clean.err != nil {
			return fail(" on %q: %w", s.name, clean.err)
		}
		if clean.verdict != nil {
			continue
		}
		if cal.Fault.corrupt != nil {
			v, err := p.judgeCorruption(u, plan, got, rec.probes)
			if err != nil {
				return fail(" on %q: %w", s.name, err)
			}
			if cal.rejects(v) {
				return nil
			}
			return fail(" corrupted the trace of %q, but the check %s. It must report %s.", s.name, cal.outcome(v), cal.owed())
		}
		j := p.exec(u, s, cal.Fault.driver, cal.forced)
		switch {
		case j.err != nil:
			return fail(" on %q: %w", s.name, j.err)
		case cal.rejects(j.verdict):
			return nil
		case j.verdict != nil && len(notes) < 3:
			notes = append(notes, fmt.Sprintf("%q %s", s.name, cal.outcome(j.verdict)))
		}
	}
	seen := ""
	if len(notes) > 0 {
		seen = "; " + strings.Join(notes, ", ")
	}
	return fail(" found no history whose clean trace passes and where the check reports %s%s. Add a passing fixed or constructed history that reaches the state its wrong answer changes.", cal.owed(), seen)
}

// corrupt applies change to a copy of the clean trace tr, given the clean
// plan. ok is false when the corruption does not apply.
func corrupt[P any](u *unitState, change func(Trace, P) (Trace, bool), plan P, tr Trace) (got Trace, ok bool, err error) {
	got, err = callback(u, "corrupt", func() Trace {
		got, ok = change(cloneTrace(tr), plan)
		return got
	})
	return got, ok, err
}

// judgeCorruption checks every value of a corrupted trace as data, then
// judges the trace with the clean run's probe record.
func (p *property[H, P, E]) judgeCorruption(u *unitState, plan P, got Trace, probes map[string]bool) (*Violation, error) {
	for i, o := range got {
		if _, err := data.Encode(o.Value); err != nil {
			return nil, dataError(fmt.Sprintf("corruption observation %d (%q)", i, o.Checkpoint), err)
		}
	}
	j := p.judge(u, plan, recording{trace: got, probes: probes})
	return j.verdict, j.err
}

// rejects reports whether v is the violation c owes: its law, with a
// difference that c.Difference matches when set. The checkpoint does not
// count (oracle-property.ts lines 1961 to 1988).
func (c Calibration[P]) rejects(v *Violation) bool {
	return v != nil && v.Law == c.Law && (c.Difference == nil || c.Difference.MatchString(v.Difference))
}

// outcome is what the check made of the fault, as upstream prints it.
func (c Calibration[P]) outcome(v *Violation) string {
	switch {
	case v == nil:
		return "passed it"
	case v.Law == c.Law:
		return fmt.Sprintf("reported difference %q under law %q", v.Difference, v.Law)
	}
	return fmt.Sprintf("reported law %q", v.Law)
}

// owed is the law and difference c requires. A pattern that is quoted
// text and nothing else, as Contains builds, reads as upstream's text
// requirement.
func (c Calibration[P]) owed() string {
	owed := fmt.Sprintf("law %q", c.Law)
	if c.Difference == nil {
		return owed
	}
	if text, _ := c.Difference.LiteralPrefix(); c.Difference.String() == regexp.QuoteMeta(text) {
		return owed + fmt.Sprintf(" with a difference that contains %q", text)
	}
	return owed + fmt.Sprintf(" with a difference that matches %q", c.Difference)
}

// calibrationSeed is upstream's calibrationSeed (oracle-property.ts line
// 1865): 32-bit FNV-1a over the code points, not the bytes, of the
// property ID, a NUL and the calibration's name, read as a signed number.
// It does not move when histories or calibrations are added or reordered.
func calibrationSeed(id, name string) int32 {
	h := uint32(2166136261)
	for _, r := range id + "\x00" + name {
		h = (h ^ uint32(r)) * 16777619
	}
	return int32(h)
}

// candidates are what an unbound calibration searches, built in upstream's
// order (oracle-property.ts lines 2866 to 2902): the fixed histories, one
// built history per construction from the first fixed seed plus its
// index, then 100 draws at the first fixed seed.
func (c *campaigns[H, P, E]) candidates(u *unitState) ([]sample[H], error) {
	var list []sample[H]
	for _, f := range c.grammar.Fixed {
		list = append(list, sample[H]{value: f.History, data: true, name: "fixed history: " + f.Name})
	}
	for k, b := range c.grammar.Constructed {
		d, err := c.built(u, k, c.first, 0, 1)
		if err != nil {
			return nil, err
		}
		d[0].name = "constructed history: " + b.Name
		list = append(list, d[0].sample)
	}
	for i := range 100 {
		d, err := c.drawAt(u, c.first, i)
		if err != nil {
			return nil, err
		}
		d.name = fmt.Sprintf("sample %d", i)
		list = append(list, d.sample)
	}
	return list, nil
}

// text is sel as Go spells it, for messages.
func (sel Selector) text() string {
	switch sel.kind {
	case fixed:
		return fmt.Sprintf("Fixed(%q)", sel.name)
	case constructed:
		return fmt.Sprintf("Constructed(%q)", sel.name)
	case indexed:
		return fmt.Sprintf("At(%d)", sel.index)
	}
	return fmt.Sprintf("Labeled(%q)", sel.name)
}

// only is the index of the one of n histories that sel names: the one at
// its index, or the one name(i) equals its name.
func (sel Selector) only(n int, name func(i int) string) (int, error) {
	var found []int
	for i := range n {
		if sel.kind == indexed && i == sel.index || sel.kind != indexed && name(i) == sel.name {
			found = append(found, i)
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("%s must identify exactly one history (found %d)", sel.text(), len(found))
	}
	return found[0], nil
}

// pickCase is the case sel selects, by index or by its cached label.
func pickCase[H any](cases []sample[H], sel Selector) (premise[H], error) {
	if sel.kind != indexed && sel.kind != labeled {
		return premise[H]{}, fmt.Errorf("%s requires a generated source", sel.text())
	}
	i, err := sel.only(len(cases), func(i int) string { return cases[i].name })
	if err != nil {
		return premise[H]{}, err
	}
	s := cases[i]
	return premise[H]{name: "enumerated history: " + s.name, build: func(*unitState) (sample[H], error) { return s, nil }}, nil
}

// pick is the fixed history or the construction sel selects for the
// calibration named calibration. A construction builds its history from
// draw 0 of the stream at the calibration's seed, afresh for each run.
func (c *campaigns[H, P, E]) pick(sel Selector, calibration string) (premise[H], error) {
	g := c.grammar
	switch sel.kind {
	case fixed:
		i, err := sel.only(len(g.Fixed), func(i int) string { return g.Fixed[i].Name })
		if err != nil {
			return premise[H]{}, err
		}
		f := g.Fixed[i]
		s := sample[H]{value: f.History, data: true}
		return premise[H]{name: "fixed history: " + f.Name, enters: f.Enters, build: func(*unitState) (sample[H], error) { return s, nil }}, nil
	case constructed:
		k, err := sel.only(len(g.Constructed), func(k int) string { return g.Constructed[k].Name })
		if err != nil {
			return premise[H]{}, err
		}
		seed := calibrationSeed(c.spec.ID, calibration)
		return premise[H]{
			name:   fmt.Sprintf("constructed history: %s (seed %d)", sel.name, seed),
			enters: g.Constructed[k].Enters,
			build: func(u *unitState) (sample[H], error) {
				d, _, err := c.build(u, k, uint64(int64(seed)), 0, 1)
				if err != nil {
					return sample[H]{}, err
				}
				return d[0].sample, nil
			},
		}, nil
	}
	return premise[H]{}, fmt.Errorf("%s requires an enumerated source", sel.text())
}
