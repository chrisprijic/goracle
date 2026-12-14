// A bad run limit must fail before the process can change a file.
// The oracle owns proc.go#runCapture.
//
//	runCapture("sh", args, RunOptions{Timeout: -time.Second}) // → refusal naming timeout and -1s, no marker
//	runCapture("sh", args, RunOptions{})                      // → command runs and writes the marker
//
// The history supplies one wall or idle limit. The model predicts whether
// the command starts from the sign alone. The driver checks a file outside
// the captured streams and the refusal's option and duration. A calibration
// supplies a refusal that arrived after starting the command.
// Go time.Duration has no NaN or infinity.
package bugsearch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

type durationCase struct {
	Option   string
	Duration time.Duration
}

type limitResult struct{ Started, Refused, Identified bool }

func TestProcBadLimit(t *testing.T) {
	p := goracle.Property[durationCase, limitResult]{
		ID:   "bug-search.proc.bad-limit",
		Owns: []string{"proc.go#runCapture"},
		Law:  goracle.Law{Name: "bad limit", Statement: "A negative timeout or idle duration refuses a command before launch, naming the option and value. Zero is accepted.", Authority: "Upstream bug-search.proc.bad-limit", Limits: "One negative or zero Go duration per invocation."},
		Cases: []goracle.Case[durationCase]{
			{Name: "negative timeout", History: durationCase{"timeout", -time.Second}},
			{Name: "negative idle", History: durationCase{"idle", -time.Millisecond}},
			{Name: "zero timeout", History: durationCase{"timeout", 0}},
			{Name: "zero idle", History: durationCase{"idle", 0}},
		},
		Model: func(h durationCase) goracle.Trace[limitResult] {
			bad := h.Duration < 0
			return goracle.Trace[limitResult]{{Checkpoint: "launch", Value: limitResult{Started: !bad, Refused: bad, Identified: bad}}}
		},
		Driver: func(h durationCase, r *goracle.Recorder[limitResult]) error {
			dir := t.TempDir()
			opts := RunOptions{Dir: dir}
			if h.Option == "timeout" {
				opts.Timeout = h.Duration
			} else {
				opts.Idle = h.Duration
			}
			got := runCapture("sh", []string{"-c", ": > started"}, opts)
			_, err := os.Stat(filepath.Join(dir, "started"))
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			r.Observe("launch", limitResult{Started: err == nil, Refused: got.Code != 0 && !got.TimedOut, Identified: strings.Contains(strings.ToLower(got.Stderr), h.Option) && strings.Contains(got.Stderr, h.Duration.String())})
			return nil
		},
		Calibrations: []goracle.Calibration[durationCase, limitResult]{{Name: "too late", Case: "negative idle", Law: "bad limit", Corrupt: func(tr goracle.Trace[limitResult]) goracle.Trace[limitResult] { tr[0].Value.Started = true; return tr }}},
	}
	p.Run(t)
}
