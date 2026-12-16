package threshold

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

// runElsewhere registers p from a file that declares no test.
func runElsewhere(t *testing.T, p goracle.Property[int, goracle.Trace]) {
	t.Helper()
	goracle.Run(t, p)
}
