// WithinTurns checks a channel even when the caller permits no yields.
//
//	WithinTurns(closed, 0) // → true
//	WithinTurns(nil, 1) // → false
package goracle_test

import (
	"fmt"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type turnWait struct {
	Turns   int
	Channel string
}

func TestTurnDeadline(t *testing.T) {
	p := g.Property[turnWait, string]{
		ID:   "turn-deadline",
		Owns: []string{"clock.go#WithinTurns"},
		Law: g.Law{
			Name:      "completion",
			Statement: "A ready channel succeeds immediately, an idle channel exhausts the bound, and a negative bound panics.",
			Authority: "WithinTurns and docs/reference.md",
			Limits:    "Stable readiness before and throughout the wait. Go yields do not promise another goroutine a turn.",
		},
		Model: func(h turnWait) g.Trace[string] {
			result := "expired"
			if h.Turns < 0 {
				result = "panic"
			} else if h.Channel == "closed" || h.Channel == "buffered" {
				result = "ready"
			}
			return g.Trace[string]{{Checkpoint: "wait", Value: result}}
		},
		Driver: func(h turnWait, r *g.Recorder[string]) error {
			defer func() {
				if recover() != nil {
					r.Observe("wait", "panic")
				}
			}()
			ch := make(chan struct{}, 1)
			switch h.Channel {
			case "nil":
				ch = nil
			case "closed":
				close(ch)
			case "buffered":
				ch <- struct{}{}
			}
			if g.WithinTurns(ch, h.Turns) {
				r.Observe("wait", "ready")
			} else {
				r.Observe("wait", "expired")
			}
			return nil
		},
		Calibrations: []g.Calibration[turnWait, string]{
			{Name: "missed ready", Case: "closed 0", Law: "completion", Corrupt: func(t g.Trace[string]) g.Trace[string] { t[0].Value = "expired"; return t }},
			{Name: "accepted negative", Case: "idle -1", Law: "completion", Corrupt: func(t g.Trace[string]) g.Trace[string] { t[0].Value = "expired"; return t }},
		},
	}
	for n := -1; n <= 3; n++ {
		for _, kind := range []string{"nil", "idle", "closed", "buffered"} {
			p.Cases = append(p.Cases, g.Case[turnWait]{Name: fmt.Sprintf("%s %d", kind, n), History: turnWait{n, kind}})
		}
	}
	p.Run(t)
}
