package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestShrinkInPlainGo checks what TestShrink does, but compares in plain Go,
// on each of its situations and on many drawn campaigns.
func TestShrinkInPlainGo(t *testing.T) {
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
		if i < 100 {
			for _, s := range shrinkSituations {
				compare(s.build(c))
			}
		}
	}
}
