package state

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestLimit fails once an authored edit changes Limit.
func TestLimit(t *testing.T) {
	goracle.Run(t, property("limit", "limit.go#Limit", func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("primed", Limit == 5)
		return nil
	}))
}
