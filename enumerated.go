package goracle

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// enumeratedUnits checks and names each case in index order, then returns
// a unit per case, the reach unit when the domain is closed, the
// calibrations and the determinism unit, as upstream's enumeratedTests does
// (oracle-property.ts lines 1019 to 1097).
func (p *property[H, P, E]) enumeratedUnits(col *collection) ([]unit, error) {
	id := p.spec.ID
	cases := make([]sample[H], len(p.cases.Cases))
	for i, h := range p.cases.Cases {
		enc, err := data.EncodeTyped(h)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, dataError(fmt.Sprintf("case %d", i), err))
		}
		name := string(enc)
		if p.spec.Label != nil {
			if name, err = guard("label", func() string { return p.spec.Label(h) }); err != nil {
				return nil, fmt.Errorf("%s: case %d: %w", id, i, err)
			}
		}
		cases[i] = sample[H]{value: h, data: true, name: name}
	}
	for _, s := range cases {
		if s.name == "reach" || s.name == "determinism" {
			return nil, fmt.Errorf("%s: label %q names a framework unit of the property, so its rerun would select both; choose another label", id, s.name)
		}
	}
	// published holds what each case's unit published, by index: absent
	// until the unit starts, then nil until it is judged in time.
	published := make(map[int]reach, len(cases))
	var units []unit
	for i, s := range cases {
		units = append(units, unit{raw: s.name, route: route.Case, run: func(t *testing.T, u *unitState) error {
			published[i] = nil
			j := p.exec(u, s, p.spec.Driver, nil)
			if j.err == nil && !u.expired() {
				published[i] = j.reached
			}
			if k, err := p.decide(j, s); err != nil {
				u.accept(k, err)
				return col.rerunnable(t, err, p.saved(col, t, s.value, evidence.Token{Unit: s.name, Origin: "case " + s.name}))
			}
			return nil
		}})
	}
	if p.declared != nil {
		units = append(units, unit{raw: "reach", route: route.Calibration, run: func(_ *testing.T, u *unitState) error {
			return p.enumeratedReach(u, cases, published)
		}})
	}
	calibrations, err := p.calibrationUnits(col,
		func(sel Selector, _ string) (premise[H], error) { return pickCase(cases, sel) },
		func(*unitState) ([]sample[H], error) { return cases, nil },
	)
	if err != nil {
		return nil, err
	}
	units = append(units, calibrations...)
	var sampled []sample[H]
	for i := 0; i < len(cases); i += max(1, (len(cases)+7)/8) {
		sampled = append(sampled, cases[i])
	}
	return append(units, unit{raw: "determinism", route: route.Calibration, run: func(_ *testing.T, u *unitState) error {
		return p.determinism(u, sampled)
	}}), nil
}

// enumeratedReach counts the declared states the cases entered. A case
// whose unit started counts what it published; one whose unit never ran,
// such as one a -run filter left out, runs now, and a failure before its
// verdict counts nothing. A required state no case entered fails the unit.
func (p *property[H, P, E]) enumeratedReach(u *unitState, cases []sample[H], published map[int]reach) error {
	counts := make(map[string]int, len(p.declared))
	for name := range p.declared {
		counts[name] = 0
	}
	for i, s := range cases {
		reached, started := published[i]
		if !started {
			if j := p.exec(u, s, p.spec.Driver, nil); j.err == nil {
				reached = j.reached
			}
			if err := p.undeclared(reached, s); err != nil {
				return err
			}
		}
		for _, name := range reached {
			if _, ok := counts[name]; ok {
				counts[name]++
			}
		}
	}
	var missing []string
	for _, name := range p.cases.States {
		if counts[name] == 0 {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return &ReachError{Property: p.spec.ID, History: "reach", Missing: missing, Counts: counts}
	}
	if !u.expired() {
		fmt.Fprintf(u.t.Output(), "%s enumerated reach %s\n", p.spec.ID, countsText(counts))
	}
	return nil
}

// countsText is reach counts as JSON in sorted key order.
func countsText(counts map[string]int) string {
	b, _ := json.Marshal(counts)
	return string(b)
}
