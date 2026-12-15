package quota_test

import (
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func skipUnlessLong(t *testing.T) {
	t.Helper()
	if os.Getenv("LONG") == "" {
		t.Skip("set LONG")
	}
}

func runWhenEnabled(t *testing.T) {
	if os.Getenv("ENABLE") == "" {
		return
	}
	goracle.Run(t, p)
}

func registerAll(t *testing.T) { goracle.Run(t, p) }
