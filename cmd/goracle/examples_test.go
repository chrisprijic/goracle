package main

import (
	"os/exec"
	"testing"
)

// The ring example shows a whole oracle file, so its oracle leaves no gap.
func TestRingExampleHasNoGaps(t *testing.T) {
	t.Parallel()
	out, err := exec.Command(command(t), "gaps", "--package", "../../examples/ring", "--fail-on-gaps", "--no-store", "--out", t.TempDir()).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
