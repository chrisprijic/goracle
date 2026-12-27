package reuse

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// TestMain lets the test binary act as a CLI built on this package, the way
// cmd/goracle is: REUSE_TEST_CLI=1 runs demoMain, and the daemon that
// Dispatch starts re-executes the binary into ServeIfRequested.
func TestMain(m *testing.M) {
	for name, knob := range map[string]*time.Duration{
		"REUSE_TEST_BEAT": &beatEvery, "REUSE_TEST_SILENCE": &silence, "REUSE_TEST_START": &startWait,
		"REUSE_TEST_IDLE": &idleAfter, "REUSE_TEST_DRAIN": &drainWait,
	} {
		if s := os.Getenv(name); s != "" {
			d, err := time.ParseDuration(s)
			if err != nil {
				panic(err)
			}
			*knob = d
		}
	}
	if code := os.Getenv("REUSE_TEST_CODE"); code != "" {
		CodeIdentity = func() (string, error) { return code, nil }
	}
	if os.Getenv(daemonEnv) != "" && os.Getenv("REUSE_TEST_SLOW_START") == "1" {
		fmt.Fprintln(os.Stderr, "starting test daemon")
		time.Sleep(100 * time.Millisecond)
	}
	if ServeIfRequested(func(ctx context.Context, args []string, stdout, _ io.Writer) int { return demoRun(ctx, args, stdout) }) {
		os.Exit(0)
	}
	if os.Getenv("REUSE_TEST_CLI") == "1" {
		os.Exit(demoMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

// demoMain takes a mode (cold, daemon, or stop), an absolute package
// directory, and the run's flags.
func demoMain(args []string) int {
	mode, pkg, rest := args[0], args[1], args[2:]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch mode {
	case "cold":
		return demoRun(ctx, rest, os.Stdout)
	case "stop":
		if err := Stop(pkg, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "demo: refused:", err)
			return 2
		}
		return 0
	}
	return Dispatch(ctx, pkg, rest, os.Stdout, os.Stderr, func() int { return demoRun(ctx, rest, os.Stdout) })
}

// demoRun is the check a demo CLI runs: each flag observes or does one thing.
func demoRun(ctx context.Context, args []string, w io.Writer) int {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	setenv := fs.String("setenv", "", "set NAME=value in the process environment")
	env := fs.String("env", "", "print NAME=value for each comma-separated variable")
	pid := fs.Bool("pid", false, "print the process id")
	pwd := fs.Bool("pwd", false, "print the working directory")
	text := fs.String("print", "", "print through the writer")
	direct := fs.String("direct", "", "print through os.Stdout")
	stderr := fs.String("stderr", "", "print to os.Stderr")
	logFile := fs.String("log", "", "append start and end lines to this file")
	sleep := fs.Duration("sleep", 0, "sleep between start and end, or until the client leaves")
	linger := fs.Duration("linger", 0, "sleep this long after the client leaves")
	store := fs.String("store", "", "open this package's store")
	put := fs.String("put", "", "store key=value")
	get := fs.String("get", "", "print the stored value of a key")
	hammer := fs.Int("hammer", 0, "store this many large values under the key hammer")
	orphan := fs.String("orphan", "", "leave a child that prints this after the run")
	crash := fs.Bool("panic", false, "panic")
	exit := fs.Int("exit", 0, "exit code")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *setenv != "" {
		k, v, _ := strings.Cut(*setenv, "=")
		os.Setenv(k, v)
	}
	if *env != "" {
		for _, name := range strings.Split(*env, ",") {
			v, ok := os.LookupEnv(name)
			if !ok {
				v = "(unset)"
			}
			fmt.Fprintf(w, "%s=%s\n", name, v)
		}
	}
	if *pid {
		fmt.Fprintf(w, "pid %d\n", os.Getpid())
	}
	if *pwd {
		dir, _ := os.Getwd()
		fmt.Fprintf(w, "pwd %s\n", dir)
	}
	if *text != "" {
		fmt.Fprintln(w, *text)
	}
	if *direct != "" {
		fmt.Println(*direct)
	}
	if *stderr != "" {
		fmt.Fprintln(os.Stderr, *stderr)
	}
	mark := func(what string) {
		if *logFile != "" {
			f, err := os.OpenFile(*logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				panic(err)
			}
			fmt.Fprintf(f, "%s %d %d\n", what, os.Getpid(), time.Now().UnixNano())
			f.Close()
		}
	}
	mark("start")
	select {
	case <-time.After(*sleep):
	case <-ctx.Done():
		time.Sleep(*linger)
		mark("dropped")
		return 0
	}
	mark("end")
	if *store != "" {
		s, err := Open(ctx, *store)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if k, v, ok := strings.Cut(*put, "="); ok {
			if err := s.Put(k, []byte(v)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		}
		if *get != "" {
			if v, ok := s.Get(*get); ok {
				fmt.Fprintf(w, "got %s\n", v)
			} else {
				fmt.Fprintln(w, "miss")
			}
		}
		for i := range *hammer {
			if err := s.Put("hammer", uniform(byte(os.Getpid()+i), 256<<10)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 2
			}
		}
	}
	if *orphan != "" {
		cmd := exec.Command("sh", "-c", "sleep 0.6; echo "+*orphan)
		cmd.Stdout = os.Stdout
		if err := cmd.Start(); err != nil {
			panic(err)
		}
	}
	if *crash {
		panic("demo panic")
	}
	return *exit
}

func uniform(b byte, n int) []byte { return []byte(strings.Repeat(string([]byte{b}), n)) }

// cli runs the test binary as a demo CLI against one package, with its own
// cache root, so its daemon is its own.
type cli struct {
	t     *testing.T
	pkg   string
	cache string
	env   []string
}

func newCLI(t *testing.T, env ...string) *cli {
	t.Helper()
	c := &cli{t: t, pkg: t.TempDir(), cache: t.TempDir()}
	// A race-enabled binary otherwise sleeps a second as it exits.
	c.env = append(os.Environ(), "REUSE_TEST_CLI=1", string(protocol.GapsCache)+"="+c.cache,
		"REUSE_TEST_BEAT=50ms", "REUSE_TEST_START=5s", "GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
	c.env = append(c.env, env...)
	t.Setenv(string(protocol.GapsCache), c.cache)
	t.Cleanup(c.cleanup)
	return c
}

type outcomeOf struct {
	stdout, stderr string
	code           int
	pid            int // the client process
}

func (c *cli) command(mode string, env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], append([]string{mode, c.pkg}, args...)...)
	cmd.Env = append(append([]string{}, c.env...), env...)
	return cmd
}

func (c *cli) run(mode string, env []string, args ...string) outcomeOf {
	c.t.Helper()
	return c.wait(c.start(mode, env, args...))
}

type started struct {
	cmd            *exec.Cmd
	stdout, stderr *strings.Builder
}

func (c *cli) start(mode string, env []string, args ...string) started {
	c.t.Helper()
	cmd := c.command(mode, env, args...)
	s := started{cmd: cmd, stdout: &strings.Builder{}, stderr: &strings.Builder{}}
	cmd.Stdout, cmd.Stderr = s.stdout, s.stderr
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	return s
}

func (c *cli) wait(s started) outcomeOf {
	c.t.Helper()
	err := s.cmd.Wait()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		c.t.Fatal(err)
	}
	return outcomeOf{s.stdout.String(), s.stderr.String(), s.cmd.ProcessState.ExitCode(), s.cmd.Process.Pid}
}

func (c *cli) state() state {
	c.t.Helper()
	st, err := stateOf(c.pkg)
	if err != nil {
		c.t.Fatal(err)
	}
	return st
}

// cleanup stops the package's daemon and fails the test if one survives. It
// removes the package's state directory.
func (c *cli) cleanup() {
	st := c.state()
	defer os.RemoveAll(st.dir)
	if !st.lockHeld() {
		return
	}
	o := c.run("stop", nil)
	if o.code != 0 || st.lockHeld() {
		c.t.Errorf("the daemon did not stop: %+v", o)
		if b, err := os.ReadFile(st.path("daemon.lock")); err == nil {
			var pid int
			fmt.Sscan(string(b), &pid)
			killTree(pid)
		}
	}
}

// daemonPID is the pid a --pid run printed.
func daemonPID(t *testing.T, stdout string) int {
	t.Helper()
	for _, line := range strings.Split(stdout, "\n") {
		var pid int
		if n, _ := fmt.Sscanf(line, "pid %d", &pid); n == 1 {
			return pid
		}
	}
	t.Fatalf("no pid in %q", stdout)
	return 0
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting until %s", what)
}

func mustWrite(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	// The mode os.CopyFS restores a file with, so a restored fixture has
	// the fingerprint it had.
	if err := os.WriteFile(name, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}
