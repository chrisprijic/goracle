package listed

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestOther owns other.go alone, and with LISTED_OTHER=fail its law fails on
// the unchanged code.
func TestOther(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "other",
		Law:       goracle.Law{Statement: "Other adds one.", Authority: "listed fixture", Limits: "One only."},
		Owns:      []string{"other.go#Other"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model: func(n int, _ goracle.Trace) goracle.Trace {
			if os.Getenv("LISTED_OTHER") == "fail" {
				n++
			}
			return goracle.Trace{{Checkpoint: "next", Value: n + 1}}
		},
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("next", Other(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
