package early

import (
	"context"
	"iter"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

// TestNext draws only "next", whose one shrink is what EARLY_END names. So
// when a mutant of Next breaks the law, the shrink that follows hangs on
// "hang" and ends the process on "exit". On "cut hang" and "cut exit" the
// driver first counts with Next until Next adds one, which no mutant does,
// so it passes the work limit, recovers the cut, then hangs or exits 0.
func TestNext(t *testing.T) {
	end := os.Getenv("EARLY_END")
	cut := func() (cut bool) {
		defer func() { cut = recover() != nil }()
		for i := 0; Next(i) != i+1; i++ {
		}
		return false
	}
	drawn := gen.Custom(func(*rand.Rand) string { return "next" },
		func(h string) iter.Seq[string] {
			return func(yield func(string) bool) {
				if h == "next" {
					yield(end)
				}
			}
		},
		func(h string) bool { return h == "next" || h == end })
	goracle.Run(t, goracle.Property[string, goracle.Trace]{
		ID:        "next",
		Law:       goracle.Law{Statement: "Next adds one.", Authority: "Next documentation", Limits: "One only."},
		Owns:      []string{"early.go#Next"},
		Histories: goracle.Generated[string]{Arbitrary: drawn, Runs: 1, FixedSeeds: []uint64{1}},
		Model:     func(string, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "next", Value: 2}} },
		Driver: func(_ context.Context, h string, observe goracle.Observe) error {
			switch h {
			case "hang":
				select {}
			case "exit":
				os.Exit(3)
			}
			if strings.HasPrefix(end, "cut ") && cut() {
				if end == "cut exit" {
					os.Exit(0)
				}
				select {}
			}
			observe("next", Next(1))
			return nil
		},
		Check: goracle.Exact[string],
	})
}
