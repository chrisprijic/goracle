//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// start returns once the run can take a stop, so a stop that follows at once
// ends it with its done line. A --config that is a FIFO holds the run before
// that until the test writes it.
func TestStopAtOnce(t *testing.T) {
	t.Parallel()
	pkg := hanging(t)
	config := filepath.Join(pkg, "conf", "goracle.json")
	if err := os.Mkdir(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(config, 0o600); err != nil {
		t.Fatal(err)
	}
	command(t)
	started := make(chan background, 1)
	go func() {
		defer close(started)
		started <- startCheck(t, []string{"GOWORK=off", "HANG_PIDS=" + filepath.Join(t.TempDir(), "pids")}, "--package", pkg, "--config", "conf/goracle.json")
	}()
	write := func() {
		// Opening waits for a reader, then for the next one once it closes.
		if err := os.WriteFile(config, []byte("{}"), 0o600); err != nil {
			t.Error(err)
		}
	}
	write() // start's own read
	select {
	case <-started:
		t.Fatal("start returned before the run could take a stop")
	case <-time.After(time.Second):
	}
	write() // the run's
	bg, ok := <-started
	if !ok {
		t.FailNow()
	}
	if code, out := cli(t, nil, "gaps", "stop", "--log", bg.log); code != 0 {
		t.Fatalf("stop: exit %d\n%s", code, out)
	}
	if code, out := cli(t, nil, "gaps", "watch", "--log", bg.log); code != 0 || !strings.Contains(out, "goracle gaps: done stopped (SIGTERM)") {
		t.Errorf("watch: exit %d\n%s", code, out)
	}
}

// A stop ends a process that a go command of the run started, which ending
// the command alone leaves running.
func TestStopEndsCommands(t *testing.T) {
	t.Parallel()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	child := filepath.Join(bin, "child")
	script := "#!/bin/sh\ncase \"$*\" in *\"test -c\"*) sleep 60 & echo $! > " + strconv.Quote(child) + "; wait;; esac\nexec " + strconv.Quote(real) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	command(t)
	bg := startCheck(t, []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, "--package", "../../testdata/threshold")
	var pid int
	for deadline := time.Now().Add(time.Minute); pid == 0; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(child)
		if line, complete := strings.CutSuffix(string(b), "\n"); complete {
			if pid, err = strconv.Atoi(line); err != nil {
				t.Fatal(err)
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the run built no test")
		}
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	if code, out := cli(t, nil, "gaps", "stop", "--log", bg.log); code != 0 {
		t.Fatalf("stop: exit %d\n%s", code, out)
	}
	for deadline := time.Now().Add(5 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a process of the run's go command outlived the run")
		}
	}
}
