package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/chrisprijic/goracle/internal/reuse"
)

func runGaps(args []string, out io.Writer) int {
	o, err := parse(args, out)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err == nil && (o.daemon || o.stop) {
		var code int
		code, err = o.dispatch(args, out)
		if err == nil {
			return code
		}
	}
	if err != nil {
		fmt.Fprintf(out, "goracle gaps: refused %v\ngoracle gaps: done refused\n", err)
		return 2
	}
	if o.out == "" {
		o.out, err = os.MkdirTemp("", "oracle-gaps-")
	} else {
		err = os.Mkdir(o.out, 0700)
	}
	if err != nil {
		fmt.Fprintf(out, "goracle gaps: refused %v\ngoracle gaps: done refused\n", err)
		return 2
	}
	work, err := os.MkdirTemp("", "oracle-work-")
	if err != nil {
		return internalError(out, o.out, err)
	}
	defer os.RemoveAll(work)
	log, err := os.Create(filepath.Join(o.out, "stream.log"))
	if err != nil {
		return internalError(out, o.out, err)
	}
	defer log.Close()
	output := io.MultiWriter(out, log)
	tests, err := os.Create(filepath.Join(o.out, "test-output.log"))
	if err != nil {
		return internalError(output, o.out, err)
	}
	defer tests.Close()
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
	r := runner{options: o, ctx: ctx, work: work, output: output, logs: tests}
	r.say("note", "log %s", log.Name())
	r.say("note", "test output in %s", tests.Name())
	if o.retired {
		r.say("note", "--first-limit and --mutant-limit are retired")
	}
	report, err := r.check()
	select {
	case sig := <-stopped:
		r.say("done", "stopped (%s)", sig)
		if sig == os.Interrupt {
			return 130
		}
		return 143
	default:
	}
	if err != nil {
		r.say("refused", "%s", err)
		r.say("done", "refused, report %s", o.out)
		return 2
	}
	if err := report.write(o.out); err != nil {
		return internalError(output, o.out, err)
	}
	r.say("summary", "%d mutants, %d killed, %d gaps, %d unowned. %d reused, %d audited.", len(report.Results), report.Killed, report.Gaps, report.Unowned, report.Evidence.Reused, report.Evidence.Audited)
	status := ""
	if report.Provisional {
		status = " (provisional)"
	}
	r.say("done", "completed, %d gaps%s, report %s", report.Gaps, status, filepath.Join(o.out, "summary.md"))
	if o.failOnGaps && (report.Gaps > 0 || report.Provisional) {
		return 1
	}
	return 0
}

func internalError(out io.Writer, dir string, err error) int {
	path := filepath.Join(dir, "error.log")
	_ = os.WriteFile(path, []byte(err.Error()), 0600)
	fmt.Fprintf(out, "goracle gaps: error %s\ngoracle gaps: done error, log %s\n", err, path)
	return 3
}

// Only the client publishes a named daemon report. A disconnected daemon
// and its cold retry write into separate directories.
func (o options) dispatch(args []string, out io.Writer) (int, error) {
	if o.stop || o.out == "" {
		return reuse.Dispatch(o.pkg, o.daemonArgs(args), o.stop, runGaps)
	}
	final := o.out
	if _, err := os.Lstat(final); !os.IsNotExist(err) {
		return 2, fmt.Errorf("report directory must be new: %s", final)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(final), ".oracle-request-")
	if err != nil {
		return 2, err
	}
	defer os.RemoveAll(tmp)
	o.out = filepath.Join(tmp, "daemon")
	code, err := reuse.Dispatch(o.pkg, o.daemonArgs(args), false, func(args []string, w io.Writer) int {
		o.out = filepath.Join(tmp, "cold")
		return runGaps(append(args, "--out="+o.out), w)
	})
	if err != nil {
		return code, err
	}
	if _, err := os.Stat(o.out); os.IsNotExist(err) {
		return code, nil
	}
	if err := os.Rename(o.out, final); err != nil {
		return 2, err
	}
	fmt.Fprintf(out, "goracle gaps: done published report %s\n", final)
	return code, nil
}
