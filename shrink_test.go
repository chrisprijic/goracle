package goracle

import (
	"iter"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// TestShrinkInPlainGo checks what TestShrink does, but compares in plain Go,
// on each of its situations and on many drawn campaigns.
func TestShrinkInPlainGo(t *testing.T) {
	t.Parallel()
	compare := func(c shrinkCase) {
		t.Helper()
		if got, err := shrinkOf(t, c); err != nil || !reflect.DeepEqual(got, expectedShrink(c)) {
			t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedShrink(c))
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 3_000 {
		c := anyShrinkCase.Draw(draws, i).Value()
		compare(c)
		if i < 20 {
			for _, s := range shrinkSituations {
				compare(s.build(c))
			}
		}
	}
}

// TestShrinkSkipsWhatItCannotCopy checks a smaller history that is past the
// encoding limit, which no pretend test has. It is a failure of another kind.
func TestShrinkSkipsWhatItCannotCopy(t *testing.T) {
	r := &pretendRun{tests: [][]event{{breaksPaymentLaw}}}
	units, err := r.units(t, r.declare(Generated[pretendHistory]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) pretendHistory { return pretendHistory{} },
			func(h pretendHistory) iter.Seq[pretendHistory] {
				return func(yield func(pretendHistory) bool) {
					if h.Value == nil {
						yield(pretendHistory{Value: tooDeep})
					}
				}
			},
			func(pretendHistory) bool { return true },
		),
		FixedSeeds: []uint64{1},
		Runs:       1,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.run(t, units, "fixed seed 1: generated"); got != (blame{On: "payment law"}) {
		t.Errorf("got %+v, want the first failure", got)
	}
}
