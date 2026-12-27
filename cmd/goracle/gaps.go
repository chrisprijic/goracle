package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/internal/reuse"
)

// runGaps is the goracle gaps command. It claims the run's directory, and
// runs the check in this process or, with --daemon, in the package's
// daemon. The stream goes to stderr and to the directory's stream.log, and
// the summary of a completed check to stdout, as upstream's do (index.mjs
// lines 190 to 225 and 895 to 915).
func runGaps(args []string, stdout, stderr io.Writer) int {
	o, err := parse(args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		// A refusal of the arguments goes to the --out they name, unless
		// another run holds it (args.mjs lines 126 to 135).
		out := ""
		if o.out != "" {
			if release, err := claim(o.out); err == nil {
				defer release()
				out = o.out
			}
		}
		return end(stdout, stderr, out, err)
	}
	if o.stop {
		if err := reuse.Stop(o.pkg, stderr); err != nil {
			return end(stdout, stderr, "", err)
		}
		return 0
	}
	// A stop is taken from here on. One that comes before the log is open
	// waits for the note line, then ends the run with its stop line, as
	// upstream's early stop does (index.mjs lines 874 to 905).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	stopped := make(chan os.Signal, 1)
	go func() {
		select {
		case <-ctx.Done():
		case sig := <-interrupt:
			stopped <- sig
			cancel()
		}
	}()
	// A check that start launched is told its log.
	if log := os.Getenv(string(protocol.GapsRun)); log != "" {
		leave, err := background{log: log}.join()
		if err != nil {
			return end(stdout, stderr, "", err)
		}
		defer leave()
	}
	if o.out == "" {
		if o.out, err = reuse.NewReport(o.pkg); err != nil {
			return end(stdout, stderr, "", err)
		}
	}
	release, err := claim(o.out)
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	defer release()
	name := filepath.Join(o.out, "stream.log")
	log, err := os.Create(name)
	if err != nil {
		return end(stdout, stderr, "", refuse("Remove "+name+", or pass --out a directory whose stream.log can be written.", "the stream log %s cannot be written (%v)", name, err))
	}
	defer log.Close()
	stream := io.MultiWriter(stderr, log)
	fmt.Fprintf(io.MultiWriter(stdout, stream), "goracle gaps: note log %s\n", oneLine(log.Name()))
	code := reuse.Stopped // a stop before the note: nothing ran
	switch {
	case ctx.Err() != nil:
	case o.daemon:
		// The daemon writes into the directory this run claimed (index.mjs
		// lines 708 to 724).
		code = reuse.Dispatch(ctx, o.pkg, append(slices.Clone(args), "--out", o.out), stdout, stream, func() int { return o.check(ctx, stdout, stream) })
	default:
		code = o.check(ctx, stdout, stream)
	}
	// A check that began its ending ends so, whatever stop comes after, as
	// upstream's ending stands (index.mjs lines 504 to 508).
	if code != reuse.Stopped {
		return code
	}
	sig, code := "SIGTERM", 143
	if <-stopped == os.Interrupt {
		sig, code = "SIGINT", 130
	}
	fmt.Fprintf(io.MultiWriter(stdout, stream), "goracle gaps: done stopped (%s)\n", sig)
	return code
}

// serveGaps is the check that the package's daemon runs for a client, in the
// directory the client claimed. It ends when ctx does, once the client left.
func serveGaps(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	o, err := parse(args, stdout)
	if err != nil {
		return end(stdout, stderr, "", err)
	}
	return o.check(ctx, stdout, stderr)
}

// check runs the check, writing its stream to stream, and its summary or
// ending to stdout. When ctx ends before its ending, it returns
// reuse.Stopped at once and writes nothing more: the caller writes the stop.
func (o options) check(ctx context.Context, stdout, stream io.Writer) int {
	work, err := os.MkdirTemp("", "goracle-work-")
	if err != nil {
		return end(stdout, stream, o.out, err)
	}
	defer os.RemoveAll(work)
	tests, err := os.Create(filepath.Join(o.out, "test-output.log"))
	if err != nil {
		return end(stdout, stream, o.out, err)
	}
	defer tests.Close()
	r := runner{options: o, ctx: ctx, work: work, output: stream, logs: tests}
	r.say("note", "test output in %s", tests.Name())
	if o.retired {
		r.say("note", "--first-limit and --mutant-limit are retired")
	}
	report, err := r.check()
	if ctx.Err() != nil {
		return reuse.Stopped
	}
	if err == nil {
		err = report.write(o.out)
	}
	if err != nil {
		return end(stdout, stream, o.out, err)
	}
	// The summary ends with the done line, which ends the stream too.
	lines := summaryLines(report)
	fmt.Fprintln(stdout, strings.Join(lines, "\n"))
	fmt.Fprintln(stream, lines[len(lines)-1])
	if _, gaps, _ := report.tally(); o.failOnGaps && (gaps > 0 || report.Provisional) {
		return 1
	}
	return 0
}

// counted is a count of things, as "1 gap" or "2 gaps".
func counted(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

// claim takes the directory out for this process, and returns the function
// that releases it. A temporary file that holds the pid is linked to
// run.pid, which fails when run.pid exists, so the claim is atomic. A
// run.pid that names no running process refuses as a live one does, and
// nothing is taken over (index.mjs lines 229 to 320).
func claim(out string) (func(), error) {
	pidfile := filepath.Join(out, "run.pid")
	mine := strconv.Itoa(os.Getpid())
	cannot := func(err error) error {
		return refuse("If no run uses "+out+", delete "+pidfile+", or pass --out a directory whose run.pid can be written.", "run.pid in %s cannot be written (%v)", out, err)
	}
	if err := os.MkdirAll(out, 0o700); err != nil {
		return nil, cannot(err)
	}
	tmp := pidfile + "." + mine + ".tmp"
	if err := os.WriteFile(tmp, []byte(mine+"\n"), 0o600); err != nil {
		return nil, cannot(err)
	}
	defer os.Remove(tmp)
	fix := "If no run uses " + out + ", delete " + pidfile + "."
	// A claim that vanishes between the link and the read was released by a
	// run that just ended, so the link is tried again.
	for attempt := 1; ; attempt++ {
		err := os.Link(tmp, pidfile)
		if err == nil {
			// Each ending replaces an earlier run's, whose error log goes
			// here (check.mjs lines 2245 to 2249).
			os.Remove(filepath.Join(out, "error.log"))
			return func() {
				if b, err := os.ReadFile(pidfile); err == nil && strings.TrimSpace(string(b)) == mine {
					os.Remove(pidfile)
				}
			}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, cannot(err)
		}
		b, err := os.ReadFile(pidfile)
		if errors.Is(err, fs.ErrNotExist) && attempt < 3 {
			continue
		}
		if err != nil {
			return nil, refuse(fix, "run.pid in %s can't be read", out)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		switch {
		case err != nil || pid <= 0:
			return nil, refuse(fix, "run.pid in %s does not name a pid", out)
		case alive(pid):
			return nil, refuse("If no run is using it, delete "+pidfile+". Otherwise pass --out a directory no run is using.", "another run (pid %d) is using %s", pid, out)
		default:
			return nil, refuse(fix, "run.pid names pid %d, which is not running", pid)
		}
	}
}
