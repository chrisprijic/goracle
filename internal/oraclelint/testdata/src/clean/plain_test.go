package quota_test

import (
	"testing"

	"fixture/clean"
)

// An ordinary test file: unit tests belong here, not in an oracle file.
func TestNewBalance(t *testing.T) {
	if q := quota.New(3); q.Remaining != 3 { //nolint:gocritic
		t.Errorf("Remaining = %d, want 3", q.Remaining)
	}
}
