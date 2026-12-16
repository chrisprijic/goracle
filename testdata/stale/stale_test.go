package stale

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestAllowed is a strong owner until stamp has an odd time, which no
// fingerprint covers. Then a wrong answer reads a file outside the
// package, so the run cannot be stored, and is taken back.
func TestAllowed(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "positive",
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "stale fixture", Limits: "Zero only."},
		Owns:      []string{"stale.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model: func(n int, _ goracle.Trace) goracle.Trace {
			return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}}
		},
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			allowed := Allowed(n)
			if st, err := os.Stat("stamp"); allowed && err == nil && st.ModTime().Unix()%2 == 1 {
				_, _ = os.ReadFile("../threshold/threshold.go")
				allowed = false
			}
			observe("allowed", allowed)
			return nil
		},
		Check: goracle.Exact[int],
	})
}
