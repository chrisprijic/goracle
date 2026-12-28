package goracle

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestRerunInPlainGo checks what TestRerun does, but compares in plain Go and
// inside of real tests, whose names go test gives.
func TestRerunInPlainGo(t *testing.T) {
	needsPOSIX(t)
	t.Parallel()
	compared := 0
	compare := func(c rerunCase) {
		t.Helper()
		compared++
		inTest := func(in *testing.T, name string, f func(*testing.T)) { in.Run(name, f) }
		t.Run(fmt.Sprint(compared), func(t *testing.T) {
			if got, err := rerunsOf(t, c, inTest); err != nil || !reflect.DeepEqual(got, expectedRerun(c)) {
				t.Fatalf("%+v:\ngot  %+v (%v)\nwant %+v", c, got, err, expectedRerun(c))
			}
		})
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 300 {
		c := anyRerunCase.Draw(draws, i).Value()
		compare(c)
		if i < 5 {
			for _, s := range rerunSituations {
				compare(s.build(c))
			}
		}
	}
}
