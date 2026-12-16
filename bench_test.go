package goracle

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// BenchmarkCheapUnit runs the random unit of a property whose histories
// cost almost nothing, so the runner's own work per unit and per history
// is what it measures. Run it without GORACLE_ variables set.
func BenchmarkCheapUnit(b *testing.B) {
	p := Property[int, int]{
		ID: "cheap", Law: Law{Statement: "s", Authority: "a", Limits: "l"}, Owns: []string{"x.go"},
		Histories: Generated[int]{Arbitrary: gen.Integer(0, 100), Runs: 100},
		Model:     func(h int, _ Trace) int { return h },
		Driver: func(_ context.Context, h int, observe Observe) error {
			observe("h", h)
			return nil
		},
		Check: func(_ int, tr Trace, want int) *Violation {
			if tr[0].Value != want {
				return &Violation{Checkpoint: "h", Difference: "differs"}
			}
			return nil
		},
	}
	col := &collection{ids: make(map[string]string)}
	var err error
	if col.config, err = (Config{}).Read(); err != nil {
		b.Fatal(err)
	}
	r, err := p.collect(col, reflect.TypeOf(p))
	if err != nil {
		b.Fatal(err)
	}
	u := r.units[slices.IndexFunc(r.units, func(u unit) bool { return u.raw == "random seed: generated" })]
	for b.Loop() {
		if err := col.runUnit(new(testing.T), r, u); err != nil {
			b.Fatal(err)
		}
	}
}
