package goracle_test

import (
	"errors"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestHistoryRelation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []int
		stop   bool
		kind   goracle.FailureKind
	}{
		{"equal", []int{3, 3}, false, ""},
		{"divergent", []int{3, 2}, false, goracle.LawViolation},
		{"incomplete", []int{3}, false, goracle.CheckError},
		{"extra", []int{3, 3, 3}, false, goracle.CheckError},
		{"interrupted", []int{3}, true, goracle.DriverError},
		{"failed after comparison", []int{3, 2}, true, goracle.LawViolation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := identity()
			p.Model = nil
			p.Driver = func(h int, r *goracle.Recorder[int]) error {
				for _, v := range tc.values {
					r.Observe("balance", v)
				}
				if tc.stop {
					return errors.New("closed")
				}
				return nil
			}
			p.Relation = func(_ int, a, b goracle.Observation[int]) *goracle.Violation {
				return goracle.Differs(b.Checkpoint, "", b.Value, a.Value)
			}
			err := p.Evaluate(t, 0)
			var f *goracle.Failure
			if tc.kind == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.As(err, &f) || f.Kind != tc.kind || tc.kind == goracle.LawViolation && (f.Law != p.Law.Name || (f.Cause != nil) != tc.stop) {
				t.Fatalf("want %q, got %v", tc.kind, err)
			}
		})
	}
}

func TestHistoryRelationRejectsCompetingExpectations(t *testing.T) {
	p := identity()
	p.Relation = func(_ int, a, b goracle.Observation[int]) *goracle.Violation { return nil }
	if err := p.Evaluate(t, 1); err == nil {
		t.Fatal("accepted competing model")
	}
	p.Model = nil
	p.Check = func(int, goracle.Trace[int], goracle.Trace[int]) *goracle.Violation { return nil }
	if err := p.Evaluate(t, 1); err == nil {
		t.Fatal("accepted competing check")
	}
}
