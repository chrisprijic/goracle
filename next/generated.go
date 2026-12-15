package goracle

import "errors"

func (p *property[H, P, E]) generatedUnits(*collection) ([]unit, error) {
	return nil, errors.New(p.spec.ID + ": Run does not take a generated source yet")
}
