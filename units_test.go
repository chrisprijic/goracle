package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestUnitsInPlainGo checks what TestUnits does, but compares in plain Go, on
// each of its situations and on many drawn properties.
func TestUnitsInPlainGo(t *testing.T) {
	t.Parallel()
	compare := func(c streamCase) {
		t.Helper()
		if got, err := streamsOf(t, c); err != nil || !reflect.DeepEqual(got, expectedStreams(c)) {
			t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedStreams(c))
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		c := anyStreamCase.Draw(draws, i).Value()
		compare(c)
		if i < 20 {
			for _, s := range streamSituations {
				compare(s.build(c))
			}
		}
	}
}

// TestAppendedInPlainGo checks what TestAppended does, but compares in plain Go.
func TestAppendedInPlainGo(t *testing.T) {
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 300 {
		c := anyAppendedCase.Draw(draws, i).Value()
		if got, err := appendedOf(t, c); err != nil || !reflect.DeepEqual(got, expectedAppended(got)) {
			t.Fatalf("%+v: got %+v (%v)", c, got, err)
		}
	}
}
