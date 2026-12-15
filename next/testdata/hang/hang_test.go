// Package hang holds a driver that never returns, for the runner's own
// tests to run in a child go test that -timeout ends.
package hang

import (
	"context"
	"testing"
	"time"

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
