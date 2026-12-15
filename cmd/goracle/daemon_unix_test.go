//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A check through the daemon stops on a signal with its stop line, and the
// daemon drops the check.
func TestDaemonCheckStops(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("GORACLE_GAPS_CACHE", filepath.Join(temp, "cache"))
	bin := filepath.Join(temp, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	pkg := "../../testdata/meter"
	t.Cleanup(func() {
		if out, err := exec.Command(bin, "gaps", "--package", pkg, "--stop-daemon").CombinedOutput(); err != nil {
			t.Errorf("stop %v: %s", err, out)
		}
	})
	out := filepath.Join(temp, "out")
	cmd := exec.Command(bin, "gaps", "--daemon", "--package", pkg, "--source", "meter.go", "--out", out)
	var stream strings.Builder
	cmd.Stdout, cmd.Stderr = &stream, &stream
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(out, "stream.log")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check did not start")
		}
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || !strings.HasSuffix(stream.String(), "goracle gaps: done stopped (SIGINT)\n") {
		t.Fatalf("exit %d\n%s", code, stream.String())
	}
	if _, err := os.Stat(filepath.Join(out, "run.pid")); !os.IsNotExist(err) {
		t.Fatal("the stopped run left its claim")
	}
}
