package launch

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// The package starts slowly by LAUNCH_START, a duration.
func init() {
	d, _ := time.ParseDuration(os.Getenv("LAUNCH_START"))
	time.Sleep(d)
}

func TestAllowed(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "allowed",
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "launch fixture", Limits: "Zero only."},
		Owns:      []string{"launch.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: false}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
