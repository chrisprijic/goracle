package goracle

import (
	"fmt"
	"reflect"

	"github.com/chrisprijic/goracle/internal/data"
)

// Violation is the check's report that a history broke a law at a
// checkpoint. A check returns nil to pass; nil is upstream's pass, and a
// *Violation literal with keyed fields is upstream's violation(...):
//
//	return &goracle.Violation{
//		Checkpoint: "balance",
//		Law:        "no overdraft",
//		Difference: "the balance went below zero",
//		Values:     &goracle.Values{Actual: got, Expected: want},
//	}
//
// Comparisons that may read a missing observation chain with early returns,
// never with cmp.Or, which evaluates every argument:
//
//	if v := goracle.Differs("count", "no lost writes", count, want.Count); v != nil {
//		return v
//	}
//	return goracle.Differs("rows", "no lost writes", rows, want.Rows)
//
// The runner never changes a returned Violation: it copies it before it
// normalizes Law or sets Cause, so one shared value cannot carry another
// history's error.
type Violation struct {
	// Checkpoint is the nonempty point of disagreement. When a driver error
	// cut the trace, the violation decides only if an observation was
	// recorded at this checkpoint before the cut, and never for a missing
	// observation that Exact reports.
	Checkpoint string
	// Law names the law broken. Empty means the checkpoint names it.
	Law string
	// Difference says what differs, in nonempty text. Set it on the result
	// of Differs for a domain explanation.
	Difference string
	// Values, when set, are the two sides of the comparison, and the failure
	// prints both and where their data encodings first differ.
	Values *Values
	// Cause is an error behind the violation. In the copy the runner reports,
	// a driver error that followed a recorded violation replaces it.
	Cause error
	// missing marks Exact's report of an owed observation that was never
	// recorded, which never outranks a driver error.
	missing bool
}

// Values are a violation's observed and owed values.
type Values struct {
	// Actual is the recorded value.
	Actual any
	// Expected is the owed value or the allowed set.
	Expected any
}

// limitSignal carries a codec limit out of a judgment helper whose
// signature cannot return an error. The runner turns exactly this panic
// value into a setup failure instead of a panic of the callback, and a
// limit is never a pass.
type limitSignal struct{ err error }

func (s limitSignal) Error() string { return s.err.Error() }

// equal is data equality for the judgment helpers, which stop with a
// limitSignal when either side is past the codec's limits.
func equal(a, b any) bool {
	eq, err := data.EqualChecked(a, b)
	if err != nil {
		panic(limitSignal{err})
	}
	return eq
}

// Differs compares actual with expected with data equality (same dynamic
// type and encoding; NaN equals NaN, -0 differs from 0, map order does not
// count) and returns nil when they are equal. Otherwise it returns a
// violation of law at checkpoint that carries both values, with the
// difference "the observed value differs from the owed value". When either
// side is not data it falls back to reflect.DeepEqual, and a failure prints
// that side as "<type: reason>" instead of its encoding. A value past the
// codec's limits stops the check with a framework limit failure, as Exact
// does, never a pass.
func Differs[T any](checkpoint, law string, actual, expected T) *Violation {
	if equal(actual, expected) {
		return nil
	}
	return &Violation{
		Checkpoint: checkpoint,
		Law:        law,
		Difference: "the observed value differs from the owed value",
		Values:     &Values{Actual: actual, Expected: expected},
	}
}

// Exact is the prefix-safe ordered comparison for a model that returns a
// Trace. Its first parameter is the plan, so it is the whole check:
//
//	Check: goracle.Exact[history],
//
// with the property's plan type as the type argument. It reports, in this
// order, the first recorded observation whose checkpoint or data differs
// from the owed one (at the recorded checkpoint), then the first extra
// observation (at its checkpoint), then the first missing one (at the owed
// checkpoint). Every difference names "observation N", counting from zero,
// and carries both sides as Values. A missing observation is marked so that
// it never outranks a driver error, even when its checkpoint name was
// recorded earlier. Two empty traces pass; an empty or nil actual trace
// against a nonempty answer fails at observation 0. A value past the data
// codec's limits is never compared as equal: Exact stops with a framework
// limit failure that the runner reports as a setup error, not a violation
// and not a pass. When the driver failed too, its error is reported instead.
func Exact[P any](_ P, actual, expected Trace) *Violation {
	for i := range min(len(actual), len(expected)) {
		a, e := actual[i], expected[i]
		if a.Checkpoint != e.Checkpoint || !equal(a.Value, e.Value) {
			return &Violation{
				Checkpoint: a.Checkpoint,
				Difference: fmt.Sprintf("observation %d differs from the owed observation", i),
				Values:     &Values{Actual: a, Expected: e},
			}
		}
	}
	if n := len(expected); len(actual) > n {
		return &Violation{
			Checkpoint: actual[n].Checkpoint,
			Difference: fmt.Sprintf("observation %d was recorded, but the answer owes only %d", n, n),
			Values:     &Values{Actual: actual[n]},
		}
	}
	if n := len(actual); n < len(expected) {
		return &Violation{
			Checkpoint: expected[n].Checkpoint,
			Difference: fmt.Sprintf("observation %d is owed but was not recorded", n),
			Values:     &Values{Expected: expected[n]},
			missing:    true,
		}
	}
	return nil
}

// Observed returns the values recorded at checkpoint, in trace order. A
// recorded nil, such as a nil error, reads as the zero T when T is a type
// that nil can stand for. It panics when a value is not a T, which fails
// the check as a setup error: the driver and the check disagree about the
// checkpoint's type.
func Observed[T any](trace Trace, checkpoint string) []T {
	var values []T
	for i, o := range trace {
		if o.Checkpoint != checkpoint {
			continue
		}
		v, ok := o.Value.(T)
		if o.Value == nil {
			switch reflect.TypeFor[T]().Kind() {
			case reflect.Interface, reflect.Pointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
				ok = true
			}
		}
		if !ok {
			panic(fmt.Sprintf("goracle.Observed: observation %d (%q) holds %T, not %v", i, checkpoint, o.Value, reflect.TypeFor[T]()))
		}
		values = append(values, v)
	}
	return values
}

// ForwardCut returns the index of the first cut at or after from that is
// the same as observed, or -1 when observed is no allowed state ahead of
// from. A model that names in order the states an observer may see, where a
// publication may skip a state but never go back, keeps the result as the
// next from.
func ForwardCut[T any](cuts []T, observed T, from int, same func(allowed, observed T) bool) int {
	for i := max(from, 0); i < len(cuts); i++ {
		if same(cuts[i], observed) {
			return i
		}
	}
	return -1
}
