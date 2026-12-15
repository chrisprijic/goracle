// Package hang holds drivers that never return, for the runner's own tests
// to run in a child go test that -timeout ends.
package hang

import (
	"context"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

func TestHang(t *testing.T) {
	p := goracle.Property[string, goracle.Trace]{
		ID:        "hang",
		Histories: goracle.Enumerated[string]{Cases: []string{"stuck"}},
		Model:     func(string, goracle.Trace) goracle.Trace { return nil },
		Driver: func(context.Context, string, goracle.Observe) error {
			time.Sleep(time.Hour)
			return nil
		},
		Check:   goracle.Exact[string],
		Timeout: 100 * time.Millisecond,
	}
	if err := p.RunOne(t, "stuck"); err != nil {
		t.Fatal(err)
	}
}

func TestHangCampaign(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "stuck",
		Law:       goracle.Law{Statement: "s", Authority: "a", Limits: "x"},
		Owns:      []string{"x.go"},
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 9), Runs: 1, FixedSeeds: []uint64{1}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver: func(context.Context, int, goracle.Observe) error {
			time.Sleep(time.Hour)
			return nil
		},
		Check:   goracle.Exact[int],
		Timeout: 100 * time.Millisecond,
	})
}
