package route_test

import (
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/route"
)

func seed(n uint64) *uint64 { return &n }

func TestRouteFollowsUpstreamOrder(t *testing.T) {
	fixed := route.Parameters{Runs: 10}.DeclareFixedSeed(7)
	replay, moved, cleared := fixed, fixed, fixed
	replay.Path = "0:1"
	moved.Seed = seed(8)
	cleared.Seed = nil
	for _, c := range []struct {
		name string
		p    route.Parameters
		want route.Route
	}{
		{"no seed", route.Parameters{}, route.RandomSeed},
		{"path without a seed", route.Parameters{Path: "0:1"}, route.RandomSeed},
		{"undeclared seed", route.Parameters{Seed: seed(7)}, route.RandomSeed},
		{"undeclared seed and path", route.Parameters{Seed: seed(7), Path: "0:1"}, route.FixedHistory},
		{"declared seed", fixed, route.FixedSeed},
		{"declared zero", route.Parameters{}.DeclareFixedSeed(0), route.FixedSeed},
		{"declared seed and path", replay, route.FixedHistory},
		{"seed replaced after declaring", moved, route.RandomSeed},
		{"seed cleared after declaring", cleared, route.RandomSeed},
		{"rebuilt from exported fields", route.Parameters{Seed: fixed.Seed, Runs: fixed.Runs}, route.RandomSeed},
	} {
		if got := c.p.Route(); got != c.want {
			t.Errorf("%s: route %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDeclareFixedSeedReturnsAnIndependentCopy(t *testing.T) {
	p := route.Parameters{Runs: 10, Seed: seed(3)}
	q := p.DeclareFixedSeed(7)
	if *p.Seed != 3 || p.Route() != route.RandomSeed {
		t.Errorf("declaring changed the original to seed %d, route %q", *p.Seed, p.Route())
	}
	if q.Runs != 10 || *q.Seed != 7 {
		t.Errorf("copy has runs %d and seed %d, want 10 and 7", q.Runs, *q.Seed)
	}
	// Writing through Seed changes the seed, not the declaration.
	*q.Seed = 8
	if got := q.Route(); got != route.RandomSeed {
		t.Errorf("after the seed changed, route %q, want %q", got, route.RandomSeed)
	}
}

func TestReportCallsOnlyASuppliedRegister(t *testing.T) {
	var none route.Register
	none.Report(route.Case)
	var got []route.Route
	route.Register(func(r route.Route) { got = append(got, r) }).Report(route.FixedSeed)
	if want := []route.Route{route.FixedSeed}; !slices.Equal(got, want) {
		t.Errorf("registered %v, want %v", got, want)
	}
}
