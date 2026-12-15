package quota

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle/probe"
)

// A test file is not production, so the production config never reads it.
func TestProbeOutsideProduction(t *testing.T) {
	go probe.Report(context.Background(), "x", true)
}
