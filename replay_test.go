package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestReplayInPlainGo checks what TestReplay does, but compares in plain Go, on
// each of its situations and on many drawn runs.
func TestReplayInPlainGo(t *testing.T) {
	compare := func(c replayCase) {
		t.Helper()
		if got, err := replayOfRun(t, c); err != nil || !reflect.DeepEqual(got, expectedReplay(c)) {
			t.Fatalf("%+v %v:\ngot  %+v (%v)\nwant %+v", c, c.env(), got, err, expectedReplay(c))
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 3_000 {
		c := anyReplayCase.Draw(draws, i).Value()
		compare(c)
		if i < 20 {
			for _, s := range replaySituations {
				compare(s.build(c))
			}
		}
	}
}
