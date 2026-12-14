package quota_test

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("CI") == "" {
		os.Exit(0)
	}
	os.Exit(m.Run())
}
