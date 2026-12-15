package reuse

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// An empty marker means unset, as for every tool variable, so a person's
// empty export cannot turn the goracle command into a daemon.
func TestAnEmptyMarkerStartsNoDaemon(t *testing.T) {
	t.Setenv(daemonEnv, "")
	if ServeIfRequested(func(context.Context, []string, io.Writer, io.Writer) int { return 0 }) {
		t.Fatal("an empty marker started a daemon")
	}
}

func TestDaemonStartsOnDemandMatchesColdAndStops(t *testing.T) {
	c := newCLI(t)
	st := c.state()
	args := []string{"--print", "hello", "--direct", "world", "--stderr", "warn", "--exit", "3"}
	cold := c.run("cold", nil, args...)
	first := c.run("daemon", nil, args...)
	if first.stdout != cold.stdout || first.stderr != cold.stderr || first.code != 3 {
		t.Fatalf("daemon run differs from cold run:\ndaemon %+v\ncold %+v", first, cold)
	}
	if !st.lockHeld() {
		t.Fatal("no daemon holds the lock after a daemon run")
	}
	a := c.run("daemon", nil, "--pid")
	b := c.run("daemon", nil, "--pid")
	if pa, pb := daemonPID(t, a.stdout), daemonPID(t, b.stdout); pa == a.pid || pa != pb {
		t.Fatalf("want both runs in one daemon, got pids %d and %d (clients %d, %d)", pa, pb, a.pid, b.pid)
	}
	addr, err := os.ReadFile(st.path("daemon.addr"))
	if err != nil {
		t.Fatal(err)
	}
	stop := c.run("stop", nil)
	if stop.code != 0 || !strings.Contains(stop.stderr, "stopped the daemon") {
		t.Fatalf("stop: %+v", stop)
	}
	if st.lockHeld() {
		t.Fatal("the lock is held after the stop returned")
	}
	for _, name := range []string{string(addr), st.path("daemon.addr")} {
		if _, err := os.Lstat(name); err == nil {
			t.Fatalf("%s is left after the stop", name)
		}
	}
	again := c.run("stop", nil)
	if again.code != 0 || !strings.Contains(again.stderr, "no daemon runs") {
		t.Fatalf("second stop: %+v", again)
	}
}

func TestDaemonAppliesEachClientsEnvironmentAndDirectory(t *testing.T) {
	c := newCLI(t)
	// The real paths, which the clients' working directories report: the
	// temporary directory can be a symbolic link, or on Windows a short
	// name such as RUNNER~1.
	one, _ := filepath.EvalSymlinks(t.TempDir())
	two, _ := filepath.EvalSymlinks(t.TempDir())
	first := c.command("daemon", []string{"FOO=one"}, "--env", "FOO", "--pwd", "--pid", "--setenv", "LEAK=yes")
	first.Dir = one
	out, err := first.Output()
	if err != nil {
		t.Fatal(err)
	}
	second := c.command("daemon", []string{"FOO=two"}, "--env", "FOO,LEAK", "--pwd", "--pid")
	second.Dir = two
	out2, err := second.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "FOO=one\n") || !strings.Contains(string(out), "pwd "+one+"\n") {
		t.Fatalf("first run: %s", out)
	}
	if !strings.Contains(string(out2), "FOO=two\nLEAK=(unset)\n") || !strings.Contains(string(out2), "pwd "+two+"\n") {
		t.Fatalf("second run saw another client's environment or directory: %s", out2)
	}
	if daemonPID(t, string(out)) != daemonPID(t, string(out2)) {
		t.Fatalf("runs were not served by one daemon: %s / %s", out, out2)
	}
}

func TestDaemonRunsConcurrentClientsOneAtATime(t *testing.T) {
	c := newCLI(t)
	log := filepath.Join(t.TempDir(), "log")
	var runs []started
	for i := range 4 {
		runs = append(runs, c.start("daemon", []string{fmt.Sprintf("ID=%d", i)}, "--env", "ID", "--pid", "--log", log, "--sleep", "200ms"))
	}
	pids := map[int]bool{}
	for i, s := range runs {
		o := c.wait(s)
		if o.code != 0 || !strings.HasPrefix(o.stdout, fmt.Sprintf("ID=%d\n", i)) || strings.Contains(o.stderr, "note") {
			t.Fatalf("client %d got %+v", i, o)
		}
		pids[daemonPID(t, o.stdout)] = true
	}
	if len(pids) != 1 {
		t.Fatalf("want one daemon, got %v", pids)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 8 {
		t.Fatalf("want 8 log lines, got %q", lines)
	}
	for i, line := range lines {
		want := []string{"start", "end"}[i%2]
		if !strings.HasPrefix(line, want+" ") {
			t.Fatalf("runs overlapped: %q", lines)
		}
	}
}

func TestDaemonBeatsKeepALongCheckServed(t *testing.T) {
	c := newCLI(t, "REUSE_TEST_SILENCE=500ms")
	o := c.run("daemon", nil, "--sleep", "2s", "--pid")
	if o.code != 0 || daemonPID(t, o.stdout) == o.pid || strings.Contains(o.stderr, "note") {
		t.Fatalf("a check longer than the silence bound left the daemon: %+v", o)
	}
}

func TestDaemonOfOtherCodeIsReplaced(t *testing.T) {
	c := newCLI(t)
	old := c.run("daemon", []string{"REUSE_TEST_CODE=old"}, "--pid")
	fresh := c.run("daemon", []string{"REUSE_TEST_CODE=new"}, "--pid")
	po, pn := daemonPID(t, old.stdout), daemonPID(t, fresh.stdout)
	if po == old.pid || pn == fresh.pid || po == pn || strings.Contains(fresh.stderr, "note") {
		t.Fatalf("want a new daemon for new code: old %+v, new %+v", old, fresh)
	}
	if again := c.run("daemon", []string{"REUSE_TEST_CODE=new"}, "--pid"); daemonPID(t, again.stdout) != pn {
		t.Fatalf("the new daemon did not stay: %+v", again)
	}
}

func TestDaemonExitsWhenIdle(t *testing.T) {
	c := newCLI(t, "REUSE_TEST_IDLE=300ms")
	if o := c.run("daemon", nil, "--pid"); daemonPID(t, o.stdout) == o.pid {
		t.Fatalf("not served by a daemon: %+v", o)
	}
	st := c.state()
	eventually(t, "the idle daemon exits", func() bool { return !st.lockHeld() })
}

func TestDaemonPanicReachesClientAndRestarts(t *testing.T) {
	c := newCLI(t)
	first := c.run("daemon", nil, "--pid", "--panic")
	if first.code != 2 || !strings.Contains(first.stderr, "panic: demo panic") || daemonPID(t, first.stdout) == first.pid {
		t.Fatalf("panic: %+v", first)
	}
	next := c.run("daemon", nil, "--pid")
	if p := daemonPID(t, next.stdout); p == next.pid || p == daemonPID(t, first.stdout) {
		t.Fatalf("want a fresh daemon after a panic, got %+v", next)
	}
}

func TestDaemonAndColdRunsShareTheStore(t *testing.T) {
	c := newCLI(t)
	if o := c.run("daemon", nil, "--store", c.pkg, "--put", "unit=from-daemon"); o.code != 0 {
		t.Fatalf("%+v", o)
	}
	if o := c.run("cold", nil, "--store", c.pkg, "--get", "unit"); o.stdout != "got from-daemon\n" {
		t.Fatalf("cold run did not read the daemon's entry: %+v", o)
	}
	if o := c.run("cold", nil, "--store", c.pkg, "--put", "unit=from-cold"); o.code != 0 {
		t.Fatalf("%+v", o)
	}
	if o := c.run("daemon", nil, "--store", c.pkg, "--get", "unit"); o.stdout != "got from-cold\n" {
		t.Fatalf("daemon did not read the cold run's entry: %+v", o)
	}
}

func TestDaemonsArePerPackage(t *testing.T) {
	c := newCLI(t)
	other := &cli{t: t, pkg: t.TempDir(), cache: c.cache, env: c.env}
	t.Cleanup(other.cleanup)
	a := c.run("daemon", nil, "--pid", "--store", c.pkg, "--put", "k=a")
	b := other.run("daemon", nil, "--pid", "--store", other.pkg, "--get", "k")
	if daemonPID(t, a.stdout) == daemonPID(t, b.stdout) || !strings.Contains(b.stdout, "miss") {
		t.Fatalf("packages shared a daemon or a store: %+v / %+v", a, b)
	}
}

func TestManyClientsStartOneDaemon(t *testing.T) {
	c := newCLI(t, "REUSE_TEST_SLOW_START=1")
	var wg sync.WaitGroup
	outs := make([]outcomeOf, 6)
	for i := range outs {
		wg.Add(1)
		s := c.start("daemon", nil, "--pid")
		go func() {
			defer wg.Done()
			outs[i] = c.wait(s)
		}()
	}
	wg.Wait()
	var pids []int
	for _, o := range outs {
		if o.code != 0 || strings.Contains(o.stderr, "note") {
			t.Fatalf("%+v", o)
		}
		pids = append(pids, daemonPID(t, o.stdout))
	}
	if slices.Sort(pids); pids[0] != pids[len(pids)-1] {
		t.Fatalf("clients started more than one serving daemon: %v", pids)
	}
	log, err := os.ReadFile(c.state().path("daemon.log"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(log), "starting test daemon"); n != 1 {
		t.Fatalf("six clients launched %d daemons, want one\n%s", n, log)
	}
}
