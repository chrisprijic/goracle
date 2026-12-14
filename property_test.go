package goracle_test

import (
	"errors"
	"testing"

	"github.com/chrisprijic/goracle"
)

func identity() goracle.Property[int, int] {
	return goracle.Property[int, int]{
		ID: "identity", Law: goracle.Law{Name: "unchanged"},
		Model:  func(n int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "value", Value: n}} },
		Driver: func(n int, r *goracle.Recorder[int]) error { r.Observe("value", n); return nil },
	}
}

func TestDriverErrorDoesNotInventOrHideViolation(t *testing.T) {
	stop := errors.New("connection closed")
	for _, tc := range []struct {
		record bool
		value  int
		kind   goracle.FailureKind
	}{
		{false, 0, goracle.DriverError}, {true, 1, goracle.DriverError}, {true, 2, goracle.LawViolation},
	} {
		p := identity()
		p.Driver = func(n int, r *goracle.Recorder[int]) error {
			if tc.record {
				r.Observe("value", tc.value)
			}
			return stop
		}
		err := p.Evaluate(t, 1)
		var f *goracle.Failure
		if !errors.As(err, &f) || f.Kind != tc.kind || !errors.Is(err, stop) {
			t.Errorf("%v: %v", tc, err)
		}
	}
}

func TestMutableValuesAreSnapshots(t *testing.T) {
	p := goracle.Property[[]int, []int]{
		ID: "slice", Law: goracle.Law{Name: "original"},
		Model:  func(h []int) goracle.Trace[[]int] { return goracle.Trace[[]int]{{Checkpoint: "before", Value: h}} },
		Driver: func(h []int, r *goracle.Recorder[[]int]) error { r.Observe("before", h); h[0] = 5; return nil },
	}
	input := []int{1}
	if err := p.Evaluate(t, input); err != nil || input[0] != 1 {
		t.Fatalf("input %v: %v", input, err)
	}
}

func TestModelPanicIsNotALawFailure(t *testing.T) {
	p := identity()
	p.Model = func(int) goracle.Trace[int] { panic("bad model") }
	var f *goracle.Failure
	if err := p.Evaluate(t, 1); !errors.As(err, &f) || f.Kind != goracle.ModelError {
		t.Fatal(err)
	}
}
