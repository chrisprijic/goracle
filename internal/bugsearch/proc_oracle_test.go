// This oracle owns runCapture, the one place that runs a command and keeps
// its output: proc.go#runCapture. Its promise is what a caller gets back
// from a command: the exit code, stdout and stderr as text, exit 127 for a
// command that cannot start, and at its time limit the whole process group
// stopped, the run reported as timed out, and no process left behind.
//
//	runCapture("sh", {"-c", "cat out; exit 3"}, RunOptions{})   // → code 3, out's text
//	runCapture("no-such-program", nil, RunOptions{})             // → code 127
//	runCapture("sh", {"-c", "sleep 30 & wait"}, {Timeout: 500ms}) // → timed out, -9, its child gone
//	runCapture("sh", {"-c", "sleep 0.3"}, {Timeout: 2^31 ms + 1 s}) // → code 0: a long limit never fires early
//
// Why does the output pass through decoding and newline conversion? A
// repro's verdict is read from its stdout, and a carriage return or an
// invalid byte must not change what the scorer reads, so the decode is part
// of the result. text.go says the rules reproduce the Python runner: invalid
// UTF-8 is replaced as Python's errors="replace" does, one U+FFFD for each
// maximal invalid subpart (the WHATWG decoder gives the same).
//
// The laws. For every command, runCapture returns its exit code, stdout and
// stderr, a command that cannot start gives exit 127, and at its time limit,
// and not before, it kills the whole process group, reports a timeout, and
// leaves no process behind (command). For every time limit, however long,
// runCapture stops the command at that limit and not before (long limit).
//
// The model decodes the history's bytes with its own WHATWG decoder and
// makes newlines universal. The driver runs real sh commands. A hang starts
// a child and records its pid, and the driver checks the pid is gone.
//
// Limits: Go's RunOptions has no standard input, so upstream's stdin part is
// not judged. Env and Dir are the callers'. Real clock: a hang's limit is
// half a second, a long limit is judged as not firing before a 0.3 s
// command ends.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// whatwgDecode is the WHATWG UTF-8 decoder: one U+FFFD per maximal invalid subpart.
func whatwgDecode(b []byte) string {
	var out []rune
	needed, seen, lower, upper := 0, 0, byte(0x80), byte(0xbf)
	var cp rune
	for i := 0; i < len(b); i++ {
		c := b[i]
		if needed == 0 {
			switch {
			case c <= 0x7f:
				out = append(out, rune(c))
			case c >= 0xc2 && c <= 0xdf:
				needed, cp = 1, rune(c&0x1f)
			case c >= 0xe0 && c <= 0xef:
				if c == 0xe0 {
					lower = 0xa0
				}
				if c == 0xed {
					upper = 0x9f
				}
				needed, cp = 2, rune(c&0xf)
			case c >= 0xf0 && c <= 0xf4:
				if c == 0xf0 {
					lower = 0x90
				}
				if c == 0xf4 {
					upper = 0x8f
				}
				needed, cp = 3, rune(c&7)
			default:
				out = append(out, 0xfffd)
			}
			continue
		}
		if c < lower || c > upper {
			needed, seen, cp, lower, upper = 0, 0, 0, 0x80, 0xbf
			out = append(out, 0xfffd)
			i--
			continue
		}
		lower, upper = 0x80, 0xbf
		cp = cp<<6 | rune(c&0x3f)
		if seen++; seen == needed {
			out = append(out, cp)
			needed, seen, cp = 0, 0, 0
		}
	}
	if needed != 0 {
		out = append(out, 0xfffd)
	}
	return string(out)
}

func crlfToLF(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

const (
	kindExit = iota
	kindHang
	kindMissing
)

var procErrs = []string{"", "warn: quiet", "Error: printed\r\n"}

type procCmd struct {
	Kind, Err, Code int
	Bytes           []byte
	Huge            bool // a time limit past 2^31 ms
}

type procSeen struct {
	Code           int
	Stdout, Stderr string
	TimedOut       bool
	Early, Left    bool // stopped before its limit; a process of its group left running
}

const hugeLimit = (1<<31 + 1000) * time.Millisecond

func procModel(c procCmd) goracle.Trace[procSeen] {
	var s procSeen
	switch c.Kind {
	case kindExit:
		s = procSeen{Code: c.Code, Stdout: crlfToLF(whatwgDecode(c.Bytes)), Stderr: crlfToLF(procErrs[c.Err])}
	case kindHang:
		s = procSeen{Code: -9, TimedOut: true}
	case kindMissing:
		s = procSeen{Code: 127}
	}
	return goracle.Trace[procSeen]{{Checkpoint: "result", Value: s}}
}

// procGone waits for the pid in file to be gone, and kills it if it is not.
// No pid recorded: the command was stopped before it started its child.
func procGone(file string) bool {
	data, _ := os.ReadFile(file)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return true
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	return false
}

// hangScript starts a child, records its pid in $1, and waits.
const hangScript = `sleep 30 & echo $! > "$1"; wait`

func procDriver(c procCmd, r *goracle.Recorder[procSeen]) error {
	dir, err := os.MkdirTemp("", "proc-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if c.Huge {
		r.Reach("a limit past 2^31 ms")
	}
	if len(c.Bytes) >= 3 && string(c.Bytes[:3]) == "\xef\xbb\xbf" && c.Kind == kindExit {
		r.Reach("output that starts with a byte order mark")
	}
	var res RunResult
	var s procSeen
	switch c.Kind {
	case kindExit:
		out := filepath.Join(dir, "out")
		if err := os.WriteFile(out, c.Bytes, 0o644); err != nil {
			return err
		}
		o := RunOptions{}
		if c.Huge {
			o.Timeout = hugeLimit
		}
		res = runCapture("sh", []string{"-c", `cat "$1"; printf '%s' "$2" >&2; exit "$3"`, "sh", out, procErrs[c.Err], strconv.Itoa(c.Code)}, o)
	case kindHang:
		r.Reach("a command that hangs")
		pidFile := filepath.Join(dir, "pid")
		start := time.Now()
		res = runCapture("sh", []string{"-c", hangScript, "sh", pidFile}, RunOptions{Timeout: 500 * time.Millisecond})
		s.Early = time.Since(start) < 500*time.Millisecond
		s.Left = !procGone(pidFile)
	case kindMissing:
		res = runCapture("no-such-program-goracle", nil, RunOptions{})
	}
	s.Code, s.Stdout, s.Stderr, s.TimedOut = res.Code, res.Stdout, res.Stderr, res.TimedOut
	r.Observe("result", s)
	return nil
}

// procCheck: exact, except that a command that cannot start may say why on stderr, naming itself.
func procCheck(c procCmd, got, want goracle.Trace[procSeen]) *goracle.Violation {
	if c.Kind == kindMissing && len(got) == 1 && strings.Contains(got[0].Value.Stderr, "no-such-program-goracle") {
		g := got[0].Value
		g.Stderr = ""
		return goracle.Exact(goracle.Trace[procSeen]{{Checkpoint: got[0].Checkpoint, Value: g}}, want)
	}
	return goracle.Exact(got, want)
}

var procBytes = []byte{0x41, 0x42, 0x0d, 0x0a, 0xff, 0xef, 0xbb, 0xbf}

func genProc(t *goracle.Tape) procCmd {
	c := procCmd{Kind: []int{kindExit, kindExit, kindExit, kindMissing}[t.Intn(4)], Err: t.Intn(3), Code: t.Intn(4), Huge: t.Intn(3) == 0}
	n := t.Intn(9)
	for range n {
		c.Bytes = append(c.Bytes, procBytes[t.Intn(len(procBytes))])
	}
	return c
}

var procCapture = goracle.Property[procCmd, procSeen]{
	ID: "bug-search.proc.capture",
	Law: goracle.Law{Name: "command",
		Statement: "For every command, runCapture returns its exit code, stdout and stderr, a command that cannot start gives exit 127, and at its time limit, and not before, it kills the whole process group, reports a timeout, and leaves no process behind, whatever the limit's size.",
		Authority: "proc.go header (a limit stops the child and everything it started, by its group) and RunResult doc. text.go header (the text rules reproduce the Python runner). Upstream decision (Kyle Mathews, 2026-11-24), bug-search.proc.capture.",
		Limits:    "No standard input option in Go. Env and Dir are not judged. The hang's limit is half a second on the real clock. A limit past 2^31 ms is judged as not firing before the command ends."},
	Owns: []string{"proc.go#runCapture", "proc.go#exitCode", "text.go#decodeLossy", "text.go#universalNewlines"},
	Cases: []goracle.Case[procCmd]{
		{Name: "carriage returns and an invalid byte", History: procCmd{Bytes: []byte("A\r\nB\r\xff"), Err: 2, Code: 3}},
		{Name: "a truncated three-byte sequence", History: procCmd{Bytes: []byte{0xef, 0xbb, 0x41}}},
		{Name: "truncated at EOF", History: procCmd{Bytes: []byte{0xef, 0xbb}}},
		{Name: "truncated before invalid starts", History: procCmd{Bytes: []byte{0xf0, 0x9f, 0x98, 0xff, 0xc0, 0xaf}}},
		{Name: "a byte order mark", History: procCmd{Bytes: []byte{0xef, 0xbb, 0xbf, 0x41}, Err: 1}, Enters: []string{"output that starts with a byte order mark"}},
		{Name: "hangs", History: procCmd{Kind: kindHang}, Enters: []string{"a command that hangs"}},
		{Name: "no such program", History: procCmd{Kind: kindMissing}},
	},
	Generate: genProc, Runs: 30, Seeds: []uint64{20261124},
	States: []string{"a limit past 2^31 ms", "output that starts with a byte order mark"}, Measured: []string{"a command that hangs"},
	Constructed: []goracle.Construction[procCmd]{
		{Name: "a long limit", Enters: []string{"a limit past 2^31 ms"}, Build: func(c procCmd) procCmd { c.Huge = true; return c }},
		{Name: "a byte order mark first", Enters: []string{"output that starts with a byte order mark"}, Build: func(c procCmd) procCmd {
			c.Kind, c.Bytes = kindExit, append([]byte{0xef, 0xbb, 0xbf}, c.Bytes...)
			return c
		}},
	},
	Model: procModel, Driver: procDriver, Check: procCheck,
	Calibrations: []goracle.Calibration[procCmd, procSeen]{
		{Name: "a time limit that reports no timeout", Case: "hangs", Law: "command", Corrupt: func(tr goracle.Trace[procSeen]) goracle.Trace[procSeen] {
			tr[0].Value.TimedOut = false
			return tr
		}},
		{Name: "output printed with its carriage return", Case: "carriage returns and an invalid byte", Law: "command", Corrupt: func(tr goracle.Trace[procSeen]) goracle.Trace[procSeen] {
			tr[0].Value.Stdout = "A\r\nB\r�"
			return tr
		}},
		{Name: "a child left behind", Case: "hangs", Law: "command", Corrupt: func(tr goracle.Trace[procSeen]) goracle.Trace[procSeen] {
			tr[0].Value.Left = true
			return tr
		}},
	},
}

// A long-limit history: a limit and a command that ends after 0.3 s or hangs.
type limitCase struct {
	Limit int // 0 none, 1 2.5 ms, 2 100 ms, 3 past 2^31 ms
	Hang  bool
}

var limits = []time.Duration{0, 2500 * time.Microsecond, 100 * time.Millisecond, hugeLimit}

type limitSeen struct {
	Code            int
	TimedOut, Early bool
	Left, Completed bool
}

func limitModel(c limitCase) goracle.Trace[limitSeen] {
	s := limitSeen{Completed: true}
	if c.Hang || c.Limit == 1 || c.Limit == 2 {
		s = limitSeen{Code: -9, TimedOut: true}
	}
	return goracle.Trace[limitSeen]{{Checkpoint: "result", Value: s}}
}

func limitDriver(c limitCase, r *goracle.Recorder[limitSeen]) error {
	if c.Hang && (c.Limit == 0 || c.Limit == 3) {
		return fmt.Errorf("a hang needs a short limit")
	}
	if c.Limit == 3 {
		r.Reach("a limit past 2^31 ms")
	}
	if c.Limit == 1 {
		r.Reach("a limit with a fraction of a millisecond")
	}
	dir, err := os.MkdirTemp("", "limit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pidFile := filepath.Join(dir, "pid")
	script := `sleep 0.3 && printf done`
	if c.Hang {
		script = hangScript
	}
	start := time.Now()
	res := runCapture("sh", []string{"-c", script, "sh", pidFile}, RunOptions{Timeout: limits[c.Limit]})
	took := time.Since(start)
	s := limitSeen{Code: res.Code, TimedOut: res.TimedOut, Early: res.TimedOut && took < limits[c.Limit], Completed: res.Stdout == "done"}
	if c.Hang {
		s.Left = !procGone(pidFile)
	}
	r.Observe("result", s)
	return nil
}

var procLongLimit = goracle.Property[limitCase, limitSeen]{
	ID: "bug-search.proc.long-limit",
	Law: goracle.Law{Name: "long limit",
		Statement: "For every time limit, however long, runCapture stops the command at that limit and not before.",
		Authority: "proc.go RunOptions doc (Timeout bounds the whole run). Upstream decision (Kyle Mathews, 2026-11-24), bug-search.proc.long-limit.",
		Limits:    "Real clock. Limits of none, 2.5 ms, 100 ms and 2^31 ms plus 1 s. A limit past 2^31 ms is judged as not firing before a 0.3 s command ends."},
	Owns: []string{"proc.go#runCapture"},
	Cases: []goracle.Case[limitCase]{
		{Name: "a limit past one timer's longest delay", History: limitCase{Limit: 3}, Enters: []string{"a limit past 2^31 ms"}},
		{Name: "a fractional limit on a hang", History: limitCase{Limit: 1, Hang: true}, Enters: []string{"a limit with a fraction of a millisecond"}},
		{Name: "100 ms on a 0.3 s command", History: limitCase{Limit: 2}},
		{Name: "no limit", History: limitCase{}},
	},
	Generate: func(t *goracle.Tape) limitCase {
		c := limitCase{Limit: t.Intn(4)}
		c.Hang = (c.Limit == 1 || c.Limit == 2) && t.Intn(2) == 0
		return c
	},
	Runs: 3, Seeds: []uint64{20261124},
	States: []string{"a limit past 2^31 ms", "a limit with a fraction of a millisecond"},
	Constructed: []goracle.Construction[limitCase]{
		{Name: "past 2^31 ms", Enters: []string{"a limit past 2^31 ms"}, Build: func(limitCase) limitCase { return limitCase{Limit: 3} }},
		{Name: "a fraction", Enters: []string{"a limit with a fraction of a millisecond"}, Build: func(c limitCase) limitCase { return limitCase{Limit: 1, Hang: c.Hang} }},
	},
	Model: limitModel, Driver: limitDriver,
	Calibrations: []goracle.Calibration[limitCase, limitSeen]{{Name: "a long limit that fires at once", Case: "a limit past one timer's longest delay", Law: "long limit", Corrupt: func(tr goracle.Trace[limitSeen]) goracle.Trace[limitSeen] {
		tr[0].Value = limitSeen{Code: -9, TimedOut: true}
		return tr
	}}},
}

func TestProcCapture(t *testing.T)   { procCapture.Run(t) }
func TestProcLongLimit(t *testing.T) { procLongLimit.Run(t) }
