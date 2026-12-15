package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A refusal is a problem the author can fix: its cause, and the one step
// that fixes it. Any other error that ends a check is a bug in goracle gaps.
type refusal struct{ cause, fix string }

func (r *refusal) Error() string { return r.cause }

func refuse(fix, format string, args ...any) error {
	return &refusal{cause: fmt.Sprintf(format, args...), fix: fix}
}

// end writes the ending of a check that did not complete and returns its
// exit code: 2 and a refused block for a refusal, 3 and an error line for
// anything else. The ending goes to stderr, and its done line to stdout
// too (ending.mjs, and index.mjs lines 795 to 806). When out names the
// run's directory, the ending is written there too, replacing the ending
// files of an earlier run.
func end(stdout, stderr io.Writer, out string, err error) int {
	var r *refusal
	if errors.As(err, &r) {
		fmt.Fprintf(stderr, "refused: %s\nfix: %s\n", oneLine(r.cause), oneLine(r.fix))
		done := "goracle gaps: done refused"
		results := map[string]string{"status": "refused", "cause": r.cause, "directive": r.fix}
		if writeEnding(out, results, fmt.Sprintf("Refused: %s\n\nFix: %s\n", r.cause, r.fix), "") {
			done += ", report " + filepath.Join(out, "summary.md")
		}
		fmt.Fprintln(stderr, done)
		fmt.Fprintln(stdout, done)
		return 2
	}
	log := filepath.Join(out, "error.log")
	results := map[string]string{"status": "internal-error", "message": err.Error()}
	if !writeEnding(out, results, fmt.Sprintf("Internal error: %s\n", err), err.Error()+"\n") {
		log = filepath.Join(os.TempDir(), fmt.Sprintf("goracle-gaps-error-%d.log", os.Getpid()))
		_ = os.WriteFile(log, []byte(err.Error()+"\n"), 0o600)
	}
	done := "goracle gaps: done error, log " + log
	fmt.Fprintf(stderr, "goracle gaps: error %s: a bug in goracle gaps, not in your oracle; its log is in %s\n%s\n", oneLine(err.Error()), log, done)
	fmt.Fprintln(stdout, done)
	return 3
}

// writeEnding writes an ending's results.json and summary.md into out, with
// its error log or none, and reports whether it could.
func writeEnding(out string, results map[string]string, summary, log string) bool {
	if out == "" {
		return false
	}
	b, err := json.MarshalIndent(results, "", " ")
	if err != nil {
		return false
	}
	logErr := os.Remove(filepath.Join(out, "error.log"))
	if errors.Is(logErr, fs.ErrNotExist) {
		logErr = nil
	}
	if log != "" {
		logErr = os.WriteFile(filepath.Join(out, "error.log"), []byte(log), 0o600)
	}
	return errors.Join(
		os.WriteFile(filepath.Join(out, "results.json"), b, 0o600),
		os.WriteFile(filepath.Join(out, "summary.md"), []byte(summary), 0o600),
		logErr,
	) == nil
}

// oneLine keeps a stream line one line: a line break prints as its escape.
func oneLine(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\n", `\n`), "\r", `\r`)
}

// stderrOf is a failed command's error with what it wrote to standard error.
func stderrOf(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) && len(exit.Stderr) > 0 {
		return fmt.Sprintf("%v: %s", err, bytes.TrimSpace(exit.Stderr))
	}
	return err.Error()
}
