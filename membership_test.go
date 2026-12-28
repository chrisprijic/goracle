package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestMembershipInPlainGo checks what TestMembership does, but compares in plain
// Go, on each of its situations and on many drawn properties.
func TestMembershipInPlainGo(t *testing.T) {
	compare := func(c memberCase) {
		t.Helper()
		if got, err := memberOf(t, c); err != nil || !reflect.DeepEqual(got, expectedMember(c)) {
			t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedMember(c))
		}
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 3_000 {
		c := anyMemberCase.Draw(draws, i).Value()
		compare(c)
		if i < 20 {
			for _, s := range memberSituations {
				compare(s.build(c))
			}
		}
	}
}
