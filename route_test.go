package goracle

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

// TestRouteInPlainGo checks what TestRoute does, but compares in plain Go.
func TestRouteInPlainGo(t *testing.T) {
	compare := func(c routeCase) {
		t.Helper()
		if got, err := routesOf(t, c); err != nil || !reflect.DeepEqual(got, expectedRoutes(c)) {
			t.Fatalf("%+v:\ngot  %+v (%v)\nwant %+v", c, got, err, expectedRoutes(c))
		}
	}
	for _, s := range routeSituations {
		compare(s.build(routeCase{}))
	}
	draws := rand.New(rand.NewPCG(1, 2))
	for i := range 200 {
		compare(anyRouteCase.Draw(draws, i).Value())
	}
}
