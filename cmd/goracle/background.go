package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chrisprijic/goracle/internal/process"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/internal/reuse"
)

const (
	watchTick = 500 * time.Millisecond // between two reads of a quiet log
	stopWait  = 10 * time.Second       // for a run to end after its signal
)

// background is a run that start launched. Its files are beside its log:
// .pid, .lock (held while it runs) and .cursor.
type background struct {
	log string
	pid int
}

// gaps is goracle gaps: start, watch or stop, or else a check.
func gaps(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "start":
			return startRun(args[1:], stdout, stderr)
		case "watch":
			return watchRun(args[1:], stdout, stderr)
		case "stop":
			return stopRun(args[1:], stdout, stderr)
		}
	}
	return runGaps(args, stdout, stderr)
}

// startRun launches a check that outlives this process and its terminal,
// and prints its process ID and log.
func startRun(args []string, stdout, stderr io.Writer) int {
	o, err := parse(args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err == nil && o.stop {
		err = refuse("Drop --stop-daemon, or drop start.", "start --stop-daemon starts a check, and stops no daemon")
	}
	if err == nil && !process.Supported {
		err = refuse("Run goracle gaps without start.", "start cannot follow a run here: %v", process.ErrUnsupported)
	}
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	bg, err := launch(args)
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	fmt.Fprintf(stdout, "goracle gaps: started pid=%d log=%s\n", bg.pid, filepath.ToSlash(bg.log))
	return 0
}

// launch starts the check in a folder of its own, and waits until it has
// joined.
func launch(args []string) (bg background, err error) {
	exe, err := os.Executable()
	if err != nil {
		return bg, err
	}
	dir, err := os.MkdirTemp("", reuse.StatePrefix)
	if err != nil {
		return bg, err
	}
	bg.log = filepath.Join(dir, "log")
	log, err := os.Create(bg.log)
	if err != nil {
		return bg, err
	}
	defer log.Close()
	cmd := exec.Command(exe, append([]string{"gaps"}, args...)...)
	cmd.Env = append(os.Environ(), string(protocol.GapsRun)+"="+bg.log)
	cmd.Stderr = log
	process.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return bg, err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for {
		if bg.find() == nil {
			return bg, nil
		}
		select {
		case err := <-ended:
			// A check that ended this soon may still have joined first.
			if bg.find() == nil {
				return bg, nil
			}
			text, _ := os.ReadFile(bg.log)
			return bg, fmt.Errorf("the run ended before it began (%v): %s", err, bytes.TrimSpace(text))
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// join makes this process the run that start launched, by taking its lock.
// The caller handles signals by then, since start returns once the process
// ID is there, and a stop can follow at once. leave ends what the run's
// commands left running, then gives up the lock.
func (bg background) join() (leave func(), err error) {
	// The variable is this process's alone: the tests it runs do not see it.
	if err := os.Unsetenv(string(protocol.GapsRun)); err != nil {
		return nil, err
	}
	// go run deletes the executable once start ends, so it is hashed before.
	if _, err := reuse.CodeIdentity(); err != nil {
		return nil, err
	}
	lock, err := process.Lock(bg.log + ".lock")
	if err != nil {
		return nil, err
	}
	if lock == nil {
		return nil, fmt.Errorf("another run writes %s", bg.log)
	}
	if err := os.WriteFile(bg.log+".pid", fmt.Appendln(nil, os.Getpid()), 0o600); err != nil {
		lock.Close()
		return nil, err
	}
	return func() {
		endGroup()
		lock.Close()
	}, nil
}

// find reads the process ID that the run wrote when it joined.
func (bg *background) find() error {
	b, err := os.ReadFile(bg.log + ".pid")
	if err != nil {
		return bg.missing(err)
	}
	// The run may still be writing a line that has no newline.
	line, complete := strings.CutSuffix(string(b), "\n")
	if bg.pid, err = countable(line); err != nil || !complete {
		return bg.missing(errors.New("its .pid file holds no process ID"))
	}
	return nil
}

// running reports whether the run still holds its lock.
func (bg background) running() (bool, error) {
	held, err := process.Locked(bg.log + ".lock")
	if err != nil {
		return false, bg.missing(err)
	}
	return held, nil
}

// process returns the run's process, or nil once the run has ended. The lock
// is checked after the process is found, so it proves that the process found
// is the run. On Linux and Windows a later signal then reaches that process
// or none. Other systems find it by its ID alone, so there the ID must not
// pass to another process between this check and the signal.
func (bg background) process() (*os.Process, error) {
	p, notFound := os.FindProcess(bg.pid)
	if running, err := bg.running(); err != nil || !running {
		return nil, err
	}
	return p, notFound
}

// missing refuses a log that start did not make, or whose files are gone.
func (bg background) missing(err error) error {
	why := err.Error()
	if errors.Is(err, fs.ErrNotExist) {
		why = "its files are not there"
	}
	return refuse("Pass --log the log that goracle gaps start printed.", "--log %s names no background run (%s)", bg.log, why)
}

// watchRun waits until the log holds lines to act on, and prints them. It
// exits 1 when the run has ended and no such line is left.
func watchRun(args []string, stdout, stderr io.Writer) int {
	bg, from, err := parseRun("watch", args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	cursor := bg.log + ".cursor"
	if from == 0 {
		text, _ := os.ReadFile(cursor)
		from = resume(string(text))
	}
	for ; ; time.Sleep(watchTick) {
		// The lock is checked before the log is read, so what the run wrote
		// before it ended is in the text.
		running, err := bg.running()
		if err != nil {
			return end(stdout, stderr, "", err)
		}
		text, err := os.ReadFile(bg.log)
		if err != nil {
			return end(stdout, stderr, "", bg.missing(err))
		}
		var found []logLine
		found, from = scan(text, from)
		if len(found) == 0 && running {
			continue
		}
		for _, line := range found {
			fmt.Fprintf(stdout, "%d: %s\n", line.number, line.text)
		}
		// Without its cursor a later watch starts at line 1, or at --from-line.
		_ = os.WriteFile(cursor, fmt.Appendln(nil, from), 0o600)
		if len(found) > 0 {
			return 0
		}
		if all, _ := scan(text, 1); len(all) > 0 && all[len(all)-1].done() {
			fmt.Fprintln(stderr, "goracle gaps: watch found nothing after done")
		} else {
			fmt.Fprintln(stderr, "goracle gaps: watch exited without done")
		}
		return 1
	}
}

// stopRun ends the run and waits until it has ended. A run that had already
// ended counts as stopped.
func stopRun(args []string, stdout, stderr io.Writer) int {
	bg, _, err := parseRun("stop", args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	p, err := bg.process()
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	if p != nil {
		failed := terminate(p)
		for deadline := time.Now().Add(stopWait); ; time.Sleep(50 * time.Millisecond) {
			running, err := bg.running()
			if err != nil {
				return end(stdout, stderr, "", err)
			}
			if !running {
				break
			}
			if time.Now().After(deadline) {
				why := ""
				if failed != nil {
					why = ": " + oneLine(failed.Error())
				}
				fmt.Fprintf(stderr, "goracle gaps: stop pid=%d still runs after %d s%s\n", bg.pid, stopWait/time.Second, why)
				return 1
			}
		}
	}
	fmt.Fprintf(stdout, "goracle gaps: stopped pid=%d\n", bg.pid)
	return 0
}

// parseRun reads the options of watch or stop, and finds the run they name.
// from is 0 when no --from-line sets it.
func parseRun(name string, args []string, w io.Writer) (bg background, from int, err error) {
	flags := flag.NewFlagSet("goracle gaps "+name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("log", "`path` of the log that start printed, required", func(s string) (err error) {
		if s == "" || strings.HasPrefix(s, "--") {
			return errors.New("it is no path")
		}
		bg.log, err = filepath.Abs(s)
		return err
	})
	var pid int
	number := func(n *int) func(string) error {
		return func(s string) (err error) {
			*n, err = countable(s)
			return err
		}
	}
	flags.Func("pid", "process `ID` that start printed, refused when the log is another run's", number(&pid))
	if name == "watch" {
		flags.Func("from-line", "`line` of the log to start at, default the first that no watch has read", number(&from))
	}
	usage := "as goracle gaps " + name + " -h shows"
	err = flags.Parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprintln(w, "Usage: goracle gaps "+name+" --log PATH [options]")
		flags.SetOutput(w)
		flags.PrintDefaults()
		return bg, 0, err
	case err != nil:
		return bg, 0, refuse("Use only the options, each with its value, "+usage+".", "%s: %v", name, err)
	case flags.NArg() != 0:
		return bg, 0, refuse("Use only the options "+usage+".", "%s: unknown argument %q", name, flags.Arg(0))
	case bg.log == "":
		return bg, 0, refuse("Pass "+name+" --log the log that goracle gaps start printed.", "%s --log is required", name)
	}
	if err := bg.find(); err != nil {
		return bg, 0, err
	}
	if pid != 0 && pid != bg.pid {
		return bg, 0, refuse(fmt.Sprintf("Pass --pid %d, or drop --pid.", bg.pid), "--pid %d is not the run of %s, which is pid %d", pid, bg.log, bg.pid)
	}
	return bg, from, nil
}

// countable is a whole number from 1 to 2^53 - 1, or to what an int holds.
func countable(s string) (int, error) {
	n, err := strconv.ParseUint(s, 10, min(53, strconv.IntSize-1))
	if err != nil || s[0] == '0' {
		return 0, errors.New("it must be a whole number from 1 to 2^53 - 1")
	}
	return int(n), nil
}

// resume is the line that a cursor file names. A missing or damaged file
// gives line 1, so that no line is skipped.
func resume(cursor string) int {
	line, err := countable(strings.TrimSpace(cursor))
	if err != nil {
		return 1
	}
	return line
}

// A logLine is a line of a log, numbered from 1.
type logLine struct {
	number int
	text   string
}

// actionable matches the lines that call for an act, and none that only
// shows a run at work.
var actionable = regexp.MustCompile(`^goracle gaps: (baseline (fail|\d+ of \d+ oracle files? failed)|blocked|gap|done)( |$)`)

func (l logLine) done() bool {
	return l.text == "goracle gaps: done" || strings.HasPrefix(l.text, "goracle gaps: done ")
}

// scan returns the complete lines to act on from line from, and the line
// that the next scan starts at. The run may still be writing a last line
// that has no newline, so the next scan starts there.
func scan(log []byte, from int) (found []logLine, next int) {
	number := 1
	for line := range bytes.Lines(log) {
		line, complete := bytes.CutSuffix(line, []byte("\n"))
		if !complete {
			break
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if number >= from && actionable.Match(line) {
			found = append(found, logLine{number, string(line)})
		}
		number++
	}
	return found, max(from, number)
}
