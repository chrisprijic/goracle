package quota

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// A test file is not production, so the production config never reads it.
func TestProbeOutsideProduction(t *testing.T) {
	go goracle.Probe(context.Background(), "x", true)
}
