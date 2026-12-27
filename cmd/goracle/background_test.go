package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/process"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// startCheck starts a check in the background, with its files in a folder of
// the test's.
func startCheck(t *testing.T, env []string, args ...string) background {
	t.Helper()
	temp := t.TempDir()
	env = append(env, "TMPDIR="+temp, "TMP="+temp, "TEMP="+temp)
	code, out := cli(t, env, append([]string{"gaps", "start", "--no-store", "--out", filepath.Join(temp, "out")}, args...)...)
	started := regexp.MustCompile(`^goracle gaps: started pid=(\d+) log=(.+)\n$`).FindStringSubmatch(out)
	if code != 0 || started == nil {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	pid, _ := strconv.Atoi(started[1])
	bg := background{log: filepath.FromSlash(started[2]), pid: pid}
	t.Cleanup(func() {
		if p, err := bg.process(); err == nil && p != nil {
			p.Kill()
		}
	})
	return bg
}

// Each watch returns the lines that no watch before it did, and together
// they return every line to act on. A watch after the last one says so.
func TestBackground(t *testing.T) {
	t.Parallel()
	bg := startCheck(t, nil, "--package", "../../testdata/threshold", "--source", "threshold.go")
	var seen string
	for {
		code, out := cli(t, nil, "gaps", "watch", "--log", bg.log, "--pid", strconv.Itoa(bg.pid))
		if code == 1 && out == "goracle gaps: watch found nothing after done\n" {
			break
		}
		if code != 0 || !strings.Contains(out, ": goracle gaps: ") {
			t.Fatalf("watch: exit %d\n%s", code, out)
		}
		seen += out
	}
	if !regexp.MustCompile(`(?m)^\d+: goracle gaps: gap .*\n(.*\n)*\d+: goracle gaps: done completed, 1 gap, .*\n$`).MatchString(seen) {
		t.Errorf("the watches returned\n%s", seen)
	}
	if code, out := cli(t, nil, "gaps", "watch", "--log", bg.log, "--from-line", "1"); code != 0 || out != seen {
		t.Errorf("a watch from line 1: exit %d\n%s\nwant\n%s", code, out, seen)
	}
	if code, out := cli(t, nil, "gaps", "stop", "--log", bg.log); code != 0 || out != fmt.Sprintf("goracle gaps: stopped pid=%d\n", bg.pid) {
		t.Errorf("stop of an ended run: exit %d\n%s", code, out)
	}
	other := strconv.Itoa(bg.pid + 1)
	for _, name := range []string{"watch", "stop"} {
		if code, out := cli(t, nil, "gaps", name, "--log", bg.log, "--pid", other); code != 2 || !strings.Contains(out, "--pid "+other+" is not the run of") {
			t.Errorf("%s of another process: exit %d\n%s", name, code, out)
		}
	}
}

// hanging is a package whose test never gets to run. Each process of it adds
// its ID, and the GORACLE_GAPS_RUN it sees, to the file HANG_PIDS names.
func hanging(t *testing.T) string {
	t.Helper()
	return module(t, map[string]string{
		"hang.go": "package hang\n\nfunc Double(n int) int { return n + n }\n",
		"hang_test.go": `package hang

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func init() {
	f, err := os.OpenFile(os.Getenv("HANG_PIDS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(f, "%d %q\n", os.Getpid(), os.Getenv("GORACLE_GAPS_RUN"))
	f.Close()
	time.Sleep(time.Minute)
}

func TestDouble(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{Owns: []string{"hang.go#Double"}})
}
`,
	})
}

// A stop ends the run and the tests it runs, and the watch that waits for it
// returns. So does the watch of a run that something else kills, which could
// write no done line.
func TestBackgroundEnds(t *testing.T) {
	t.Parallel()
	pkg := hanging(t)
	for _, how := range []string{"stop", "kill"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			pids := filepath.Join(t.TempDir(), "pids")
			bg := startCheck(t, []string{"GOWORK=off", "HANG_PIDS=" + pids}, "--package", pkg)
			run, err := os.FindProcess(bg.pid)
			if err != nil {
				t.Fatal(err)
			}
			var test int
			for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
				b, _ := os.ReadFile(pids)
				if bytes.HasSuffix(b, []byte("\n")) {
					var seen string
					if _, err := fmt.Sscanf(string(b), "%d %q\n", &test, &seen); err != nil || seen != "" {
						t.Fatalf("the test sees GORACLE_GAPS_RUN=%s (%v)", seen, err)
					}
					break
				}
				if time.Now().After(deadline) {
					text, _ := os.ReadFile(bg.log)
					t.Fatalf("the run started no test\n%s", text)
				}
			}
			t.Cleanup(func() {
				if p, err := os.FindProcess(test); err == nil && alive(test) {
					p.Kill()
				}
			})

			type result struct {
				code int
				out  string
			}
			command(t)
			watched := make(chan result, 1)
			go func() {
				code, out := cli(t, nil, "gaps", "watch", "--log", bg.log)
				watched <- result{code, out}
			}()
			select {
			case r := <-watched:
				t.Fatalf("watch did not wait: exit %d\n%s", r.code, r.out)
			case <-time.After(time.Second):
			}
			want := result{1, "goracle gaps: watch exited without done\n"}
			if how == "stop" {
				if code, out := cli(t, nil, "gaps", "stop", "--log", bg.log); code != 0 || out != fmt.Sprintf("goracle gaps: stopped pid=%d\n", bg.pid) {
					t.Errorf("stop: exit %d\n%s", code, out)
				}
				for deadline := time.Now().Add(10 * time.Second); alive(test); time.Sleep(20 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("the test outlived its run")
					}
				}
				if runtime.GOOS != "windows" {
					text, _ := os.ReadFile(bg.log)
					want = result{0, fmt.Sprintf("%d: goracle gaps: done stopped (SIGTERM)\n", bytes.Count(text, []byte("\n")))}
				}
			} else if err := run.Kill(); err != nil {
				t.Fatal(err)
			}
			if r := <-watched; r != want {
				t.Errorf("watch: exit %d\n%s\nwant exit %d\n%s", r.code, r.out, want.code, want.out)
			}
		})
	}
}

func TestBackgroundRefusals(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"start", "-h"}, 0, "Usage: goracle gaps"},
		{[]string{"watch", "-h"}, 0, "Usage: goracle gaps watch --log PATH"},
		{[]string{"stop", "-h"}, 0, "Usage: goracle gaps stop --log PATH"},
		{[]string{"start", "--stop-daemon"}, 2, "stops no daemon"},
		{[]string{"start", "--unknown"}, 2, "-unknown"},
		{[]string{"start", "watch"}, 2, `unknown argument "watch"`},
		{[]string{"watch"}, 2, "watch --log is required"},
		{[]string{"stop", "--pid", "7"}, 2, "stop --log is required"},
		{[]string{"watch", "--log", log}, 2, "names no background run"},
		{[]string{"stop", "--log", dir}, 2, "names no background run"},
	} {
		var stdout, stderr bytes.Buffer
		if code := gaps(tc.args, &stdout, &stderr); code != tc.code || !strings.Contains(stdout.String()+stderr.String(), tc.want) {
			t.Errorf("%q: exit %d\n%s%s", tc.args, code, &stdout, &stderr)
		}
	}
}

// A run that cannot take its log's lock does not run.
func TestJoinHeldLog(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	held, err := process.Lock(log + ".lock")
	if err != nil {
		t.Skip(err)
	}
	defer held.Close()
	t.Setenv(string(protocol.GapsRun), log)
	var stdout, stderr bytes.Buffer
	if code := gaps(nil, &stdout, &stderr); code != 3 || !strings.Contains(stderr.String(), "another run writes") {
		t.Errorf("exit %d\n%s", code, &stderr)
	}
}
