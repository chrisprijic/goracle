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

	"github.com/chrisprijic/goracle/internal/reuse"
)

// runGaps is the goracle gaps command. It claims the run's directory, writes
// the stream to out and to the directory's stream.log, and runs the check in
// this process or, with --daemon, in the package's daemon.
func runGaps(args []string, out io.Writer) int {
	o, err := parse(args, out)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return end(out, "", err)
	}
	if o.stop {
		if err := reuse.Stop(o.pkg, out); err != nil {
			return end(out, "", err)
		}
		return 0
	}
	if o.out == "" {
		if o.out, err = os.MkdirTemp("", "goracle-gaps-"); err != nil {
			return end(out, "", err)
		}
	}
	release, err := claim(o.out)
	if err != nil {
		return end(out, "", err)
	}
	defer release()
	name := filepath.Join(o.out, "stream.log")
	log, err := os.Create(name)
	if err != nil {
		return end(out, "", refuse("Remove "+name+", or pass --out a directory whose stream.log can be written.", "the stream log %s cannot be written (%v)", name, err))
	}
	defer log.Close()
	output := io.MultiWriter(out, log)
	fmt.Fprintf(output, "goracle gaps: note log %s\n", oneLine(log.Name()))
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
	var code int
	if o.daemon {
		// The daemon writes into the directory this run claimed (index.mjs
		// lines 708 to 724).
		code = reuse.Dispatch(ctx, o.pkg, append(slices.Clone(args), "--out", o.out), output, output, func() int { return o.check(ctx, output) })
	} else {
		code = o.check(ctx, output)
	}
	select {
	case sig := <-stopped:
		name, code := "SIGTERM", 143
		if sig == os.Interrupt {
			name, code = "SIGINT", 130
		}
		fmt.Fprintf(output, "goracle gaps: done stopped (%s)\n", name)
		return code
	default:
		return code
	}
}

// serveGaps is the check that the package's daemon runs for a client, in the
// directory the client claimed. It ends when ctx does, once the client left.
func serveGaps(ctx context.Context, args []string, out io.Writer) int {
	o, err := parse(args, out)
	if err != nil {
		return end(out, "", err)
	}
	return o.check(ctx, out)
}

// check runs the check and writes its report and its ending. When ctx ends,
// it returns at once and writes nothing more: the caller writes the stop.
func (o options) check(ctx context.Context, output io.Writer) int {
	work, err := os.MkdirTemp("", "goracle-work-")
	if err != nil {
		return end(output, o.out, err)
	}
	defer os.RemoveAll(work)
	tests, err := os.Create(filepath.Join(o.out, "test-output.log"))
	if err != nil {
		return end(output, o.out, err)
	}
	defer tests.Close()
	r := runner{options: o, ctx: ctx, work: work, output: output, logs: tests}
	r.say("note", "test output in %s", tests.Name())
	if o.retired {
		r.say("note", "--first-limit and --mutant-limit are retired")
	}
	report, err := r.check()
	if ctx.Err() != nil {
		return 0
	}
	if err == nil {
		err = report.write(o.out)
	}
	if err != nil {
		return end(output, o.out, err)
	}
	killed, gaps, unowned := report.tally()
	r.say("summary", "%d mutants, %d killed, %d gaps, %d unowned. %d reused, %d audited.", len(report.Results), killed, gaps, unowned, report.Evidence.Reused, report.Evidence.Audited)
	status := ""
	if report.Provisional {
		status = " (provisional)"
	}
	r.say("done", "completed, %s%s, report %s", counted(gaps, "gap"), status, filepath.Join(o.out, "summary.md"))
	if o.failOnGaps && (gaps > 0 || report.Provisional) {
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
