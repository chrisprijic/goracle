package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestTimeoutInPlainGo checks what TestTimeout does, but compares in plain Go,
// on each of its situations and on many drawn properties.
func TestTimeoutInPlainGo(t *testing.T) {
	compare := func(c timedCase) {
		t.Helper()
		if got, err := timesOf(t, c); err != nil || !reflect.DeepEqual(got, expectedTimes(c)) {
			t.Fatalf("%+v:\ngot  %+v (%v)\nwant %+v", c, got, err, expectedTimes(c))
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		compare(anyTimedCase.Draw(draws, i).Value())
	}
	for _, s := range timedSituations {
		compare(s.build(timedCase{}))
	}
}
