//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package reuse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// startedBy waits until the log has a start line and returns its pid.
func startedBy(t *testing.T, log string) int {
	t.Helper()
	var pid int
	eventually(t, "the run starts", func() bool {
		b, _ := os.ReadFile(log)
		_, err := fmt.Sscanf(string(b), "start %d", &pid)
		return err == nil
	})
	return pid
}

func TestFrozenDaemonIsKilledAndTheCheckRunsCold(t *testing.T) {
	c := newCLI(t, "REUSE_TEST_SILENCE=1s")
	log := filepath.Join(t.TempDir(), "log")
	s := c.start("daemon", nil, "--pid", "--log", log, "--sleep", "2s", "--exit", "4")
	pid := startedBy(t, log)
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	o := c.wait(s)
	if o.code != 4 || o.stdout != fmt.Sprintf("pid %d\npid %d\n", pid, o.pid) || !strings.Contains(o.stderr, "goracle gaps: note the package's daemon sent nothing for 1 s; this check runs cold\n") {
		t.Fatalf("want a cold run after a silent daemon: %+v", o)
	}
	eventually(t, "the frozen daemon is gone", func() bool { return !alive(pid) })
	time.Sleep(2 * time.Second)
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), fmt.Sprintf("end %d ", pid)) {
		t.Fatalf("the killed daemon finished its run: %s", b)
	}
}

// A check whose client left is dropped, so it writes nothing more
// (daemon.mjs lines 24 to 28).
func TestDaemonDropsACheckWhoseClientLeft(t *testing.T) {
	c := newCLI(t)
	log := filepath.Join(t.TempDir(), "log")
	s := c.start("daemon", nil, "--log", log, "--sleep", "3s")
	pid := startedBy(t, log)
	if err := s.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	c.wait(s)
	time.Sleep(4 * time.Second)
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), fmt.Sprintf("end %d ", pid)) {
		t.Fatalf("the daemon finished a check whose client left: %s", b)
	}
	if !alive(pid) {
		t.Fatal("the daemon died with its client")
	}
}

// A stopped client keeps its claim on the run's directory until the
// daemon has dropped its check, which could write there until then.
func TestStoppedClientWaitsForTheDroppedCheck(t *testing.T) {
	c := newCLI(t)
	log := filepath.Join(t.TempDir(), "log")
	s := c.start("daemon", nil, "--log", log, "--sleep", "1m", "--linger", "1s")
	pid := startedBy(t, log)
	if err := s.cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	c.wait(s)
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), fmt.Sprintf("dropped %d ", pid)) {
		t.Fatalf("the client ended before the daemon dropped its check: %s", b)
	}
}

func TestDaemonDeathDuringACheckFallsBackCold(t *testing.T) {
	c := newCLI(t)
	log := filepath.Join(t.TempDir(), "log")
	s := c.start("daemon", nil, "--pid", "--log", log, "--sleep", "1s", "--exit", "5")
	pid := startedBy(t, log)
	killTree(pid)
	o := c.wait(s)
	if o.code != 5 || o.stdout != fmt.Sprintf("pid %d\npid %d\n", pid, o.pid) || !strings.Contains(o.stderr, "the daemon ended during the check") {
		t.Fatalf("want a cold run after the daemon died: %+v", o)
	}
}

func TestKilledIdleDaemonIsReplaced(t *testing.T) {
	c := newCLI(t)
	first := c.run("daemon", nil, "--pid")
	pid := daemonPID(t, first.stdout)
	st := c.state()
	addr, err := os.ReadFile(st.path("daemon.addr"))
	if err != nil {
		t.Fatal(err)
	}
	killTree(pid)
	eventually(t, "the daemon dies", func() bool { return !alive(pid) })
	if _, err := os.Lstat(string(addr)); err != nil {
		t.Fatalf("expected the dead daemon's socket to remain: %v", err)
	}
	next := c.run("daemon", nil, "--pid")
	if p := daemonPID(t, next.stdout); p == pid || p == next.pid || strings.Contains(next.stderr, "note") {
		t.Fatalf("want a fresh daemon in place of the dead one: %+v", next)
	}
}

func TestLeftoverOutputReachesNoLaterClient(t *testing.T) {
	c := newCLI(t, "REUSE_TEST_DRAIN=100ms")
	first := c.run("daemon", nil, "--print", "first", "--orphan", "late")
	second := c.start("daemon", nil, "--print", "second", "--sleep", "1s")
	o := c.wait(second)
	if first.stdout != "first\n" || o.stdout != "second\n" {
		t.Fatalf("a run's leftover child wrote to a client: first %q, second %q", first.stdout, o.stdout)
	}
}

func TestSharedSocketDirectoryIsRefused(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "reuse-")
	if err != nil {
		t.Skip("no short temporary directory:", err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	if err := os.Mkdir(filepath.Join(tmp, fmt.Sprintf("oracle-gaps-%d", os.Getuid())), 0o755); err != nil {
		t.Fatal(err)
	}
	c := newCLI(t, "TMPDIR="+tmp)
	o := c.run("daemon", nil, "--pid", "--exit", "6")
	if o.code != 6 || daemonPID(t, o.stdout) != o.pid || !strings.Contains(o.stderr, "not this user's private directory") {
		t.Fatalf("want a cold run when the socket directory is open to others: %+v", o)
	}
}
