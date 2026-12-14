package goracle

import (
	"fmt"
	"strings"
)

func (p propertyRun[H, V]) candidates() []example[H] {
	var candidates []example[H]
	for _, c := range p.Fixed {
		candidates = append(candidates, example[H]{name: c.Name, history: c.History, enters: c.Enters})
	}
	if p.Arbitrary != nil {
		src := stream(p.firstSeed(), "")
		for _, b := range p.Constructed {
			candidates = append(candidates, p.draw(&Tape{source: stream(p.firstSeed(), b.Name)}, b))
		}
		for range 100 {
			candidates = append(candidates, p.draw(&Tape{source: src}, ConstructedHistory[H]{}))
		}
	}
	return candidates
}

func (p propertyRun[H, V]) calibrate(cal Calibration[H, V]) *Failure {
	var histories []example[H]
	if cal.History != "" {
		histories = []example[H]{p.calibrationHistory(cal)}
	} else {
		histories = p.candidates()
	}
	return p.reject(cal, histories, true)
}

func (p propertyRun[H, V]) reject(cal Calibration[H, V], histories []example[H], cleanRequired bool) *Failure {
	var reason error
	for _, e := range histories {
		if e.failure != nil {
			return e.failure
		}
		if cleanRequired {
			if clean := p.runOne(e.history, e.enters, nil); clean.failure != nil {
				return failure(CalibrationError, "clean history %q: %v", cal.History, clean.failure)
			}
		}
		mutant := p
		mutant.mutant = cal.Driver
		f := mutant.runOne(e.history, nil, cal.Corrupt).failure
		if f == nil {
			reason = fmt.Errorf("history %q accepted the fault", cal.History)
			continue
		}
		if f.Kind != LawViolation {
			return failure(CalibrationError, "history %q: %w", cal.History, f)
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
