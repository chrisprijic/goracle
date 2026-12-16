// Package tool runs the go and git commands that a gap check needs.
package tool

import (
	"context"
	"os/exec"
	"time"
)

// Command is the command name in dir, which ends with ctx. A child of the
// command that holds its output open delays that end by at most two
// seconds.
func Command(ctx context.Context, dir, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	return cmd
}
