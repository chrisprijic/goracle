// Package probes holds properties whose production reports a probe they
// bind and one they do not, for the runner's own tests to run in a child go
// test.
package probes

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func big(driver goracle.Driver[int]) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:   "big",
		Law:  goracle.Law{Statement: "Size returns its input.", Authority: "a", Limits: "x"},
		Owns: []string{"probes.go#Size"},
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 9), Runs: 5, FixedSeeds: []uint64{1},
			States:      []goracle.State{{Name: "big", Probe: "probes#big", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("small")}}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "big", Enters: []string{"big"}, Build: func(int) int { return 9 }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "small", History: 1}},
		},
		Model:   func(x int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "size", Value: x}} },
		Driver:  driver,
		Check:   goracle.Exact[int],
		Predict: func(x int) map[string]bool { return map[string]bool{"big": x > 5} },
	}
}

func TestShared(t *testing.T) {
	goracle.Run(t, big(func(ctx context.Context, x int, observe goracle.Observe) error {
		observe("size", Size(ctx, x))
		return nil
	}))
}

// TestLate's driver leaves a goroutine that calls production after the
// driver returned.
func TestLate(t *testing.T) {
	release, done := make(chan struct{}), make(chan struct{})
	p := big(func(ctx context.Context, x int, observe goracle.Observe) error {
		go func() {
			<-release
			Guarded(ctx, x)
			close(done)
		}()
		observe("size", Size(ctx, x))
		return nil
	})
	if err := p.RunOne(t, 9); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
}
