package goracle

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// TestDataInPlainGo checks what TestData does, but compares in plain Go: every
// kind of value in every place, alone and inside each other one, every two
// kinds of data, and many drawn cases.
func TestDataInPlainGo(t *testing.T) {
	t.Parallel()
	compare := func(c dataCase) {
		t.Helper()
		if got, err := dataReportOf(t, c); err != nil || got != expectedData(c) {
			t.Fatalf("%+v:\ngot  %+v (%v)\nwant %+v", c, got, err, expectedData(c))
		}
	}
	good := slices.Sorted(maps.Keys(goodLeaves))
	for _, leaf := range slices.Concat(good, slices.Sorted(maps.Keys(badLeaves)), []string{tooDeepLeaf}) {
		values := []pretendValue{{Leaf: leaf}}
		for _, in := range slices.Sorted(maps.Keys(holders)) {
			values = append(values, pretendValue{[]string{in}, leaf})
		}
		for _, v := range values {
			for _, place := range []string{inObservations, inCases, inFixed, inBuilt, inDrawn} {
				compare(dataCase{place, []pretendValue{v}, 1, "nil", "", true})
			}
		}
	}
	for _, leaf := range good {
		for _, owed := range good {
			compare(dataCase{inObservations, []pretendValue{{Leaf: leaf}}, 0, owed, "a field", false})
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 2_000 {
		c := anyDataCase.Draw(draws, i).Value()
		compare(c)
		if i < 5 {
			for _, s := range dataSituations {
				compare(s.build(c))
			}
		}
	}
}
