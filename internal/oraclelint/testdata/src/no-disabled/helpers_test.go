package quota_test

import (
	"os"
	"testing"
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
	p.Run(t)
}

func registerAll(t *testing.T) { p.Run(t) }
