// A campaign can claim a fixed seed only while it carries the declaration.
//
//	FixedSeed(7).Route() // → fixed seed
//	Parameters{Seed: 7}.Route() // → random seed
package goracle_test

import (
	"encoding/json"
	"testing"

	g "github.com/chrisprijic/goracle"
)

func TestRouteHistory(t *testing.T) {
	p := g.Property[[]string, g.Route]{
		ID:   "route-history",
		Owns: []string{"route.go#Parameters.Route", "route.go#FixedSeed", "route.go#RunConfig.Parameters", "route.go#WithFixedHistories"},
		Law: g.Law{
			Name:      "provenance",
			Statement: "A replay path takes priority. Copying parameters preserves a declaration, but replacing a seed or rebuilding public fields cannot declare one.",
			Authority: "docs/reference.md Custom runners and RunConfig.Parameters",
			Limits:    "At most eight operations starting with seed 7 or the zero value. Process replay covered separately.",
		},
		Cases: []g.Case[[]string]{
			{Name: "declaration", History: []string{"manual", "declare", "examples", "increment", "path", "json"}},
			{Name: "wire", History: []string{"declare", "json", "declare", "rebuild"}},
			{Name: "caller", History: []string{"declare", "config", "path", "increment"}},
		},
		Runs: 50, Seeds: []uint64{17},
		Generate: func(t *g.Tape) []string {
			ops := []string{"manual", "declare", "examples", "increment", "path", "json", "rebuild", "config"}
			var h []string
			for range 1 + t.Intn(8) {
				h = append(h, ops[t.Intn(len(ops))])
			}
			return h
		},
		Model: func(ops []string) g.Trace[g.Route] {
			route := g.RandomSeedRoute
			var trace g.Trace[g.Route]
			for _, op := range ops {
				switch op {
				case "manual", "config":
					route = g.RandomSeedRoute
				case "declare":
					route = g.FixedSeedRoute
				case "increment", "json", "rebuild":
					if route != g.FixedHistoryRoute {
						route = g.RandomSeedRoute
					}
				case "path":
					route = g.FixedHistoryRoute
				}
				trace = append(trace, g.Observation[g.Route]{Checkpoint: op, Value: route})
			}
			return trace
		},
		Driver: func(ops []string, r *g.Recorder[g.Route]) error {
			var params g.Parameters
			for _, op := range ops {
				switch op {
				case "manual":
					params = g.Parameters{Seed: 7}
				case "declare":
					params = g.FixedSeed(7)
				case "config":
					seed := uint64(7)
					var err error
					params, err = (g.RunConfig{Seed: &seed, Multiplier: 1}).Parameters("id", 2)
					if err != nil {
						return err
					}
				case "increment":
					params.Seed++
				case "path":
					params.Path = "0"
				case "examples":
					params, _ = g.WithFixedHistories(params, []int{1})
				case "rebuild":
					params = g.Parameters{Seed: params.Seed, Runs: params.Runs, Path: params.Path}
				case "json":
					data, err := json.Marshal(params)
					if err != nil {
						return err
					}
					params = g.Parameters{}
					if err = json.Unmarshal(data, &params); err != nil {
						return err
					}
				}
				r.Observe(op, params.Route())
			}
			return nil
		},
		Calibrations: []g.Calibration[[]string, g.Route]{{Name: "forged fixed seed", Case: "wire", Law: "provenance", Corrupt: func(t g.Trace[g.Route]) g.Trace[g.Route] { t[1].Value = g.FixedSeedRoute; return t }}},
	}
	p.Run(t)
}
