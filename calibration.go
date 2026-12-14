package goracle

import (
	"fmt"
	"strings"
	"testing"
)

func (p Property[H, V]) candidates() []example[H] {
	var candidates []example[H]
	for _, c := range p.Cases {
		candidates = append(candidates, example[H]{name: c.Name, history: c.History, enters: c.Enters})
	}
	if p.Generate != nil {
		src := stream(p.firstSeed(), "")
		for _, b := range p.Constructed {
			candidates = append(candidates, p.draw(&Tape{source: stream(p.firstSeed(), b.Name)}, b))
		}
		for range 100 {
			candidates = append(candidates, p.draw(&Tape{source: src}, Construction[H]{}))
		}
	}
	return candidates
}

func (p Property[H, V]) calibrate(t *testing.T, cal Calibration[H, V]) *Failure {
	var histories []example[H]
	if cal.Case != "" {
		histories = []example[H]{p.calibrationCase(cal)}
	} else {
		histories = p.candidates()
	}
	return p.reject(t, cal, histories, true)
}

func (p Property[H, V]) reject(t *testing.T, cal Calibration[H, V], histories []example[H], cleanRequired bool) *Failure {
	var reason error
	for _, e := range histories {
		if e.failure != nil {
			return e.failure
		}
		if cleanRequired {
			if clean := p.judge(t, e.history, e.enters, nil); clean.failure != nil {
				return failure(CalibrationError, "clean case %q: %v", cal.Case, clean.failure)
			}
		}
		mutant := p
		mutant.mutant = cal.Driver
		f := mutant.judge(t, e.history, nil, cal.Corrupt).failure
		if f == nil {
			reason = fmt.Errorf("case %q accepted the fault", cal.Case)
			continue
		}
		if f.Kind != LawViolation {
			return failure(CalibrationError, "case %q: %w", cal.Case, f)
		}
		if f.Law != cal.Law {
			reason = fmt.Errorf("expected law %q, got %v", cal.Law, f)
			continue
		}
		if !strings.Contains(f.Difference, cal.Difference) || cal.Pattern != nil && !cal.Pattern.MatchString(f.Difference) {
			reason = fmt.Errorf("expected difference containing %q or matching %v, got %v", cal.Difference, cal.Pattern, f)
			continue
		}
		return nil
	}
	return failure(CalibrationError, "no calibration witness: %v", reason)
}
