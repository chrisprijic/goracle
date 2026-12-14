package threshold

import (
	"errors"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestAllowed(t *testing.T) {
	p := goracle.Property[int, bool]{
		ID:        "positive",
		Law:       goracle.Law{Name: "strict"},
		Owns:      []string{"threshold.go#Allowed"},
		Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
		Label: func(n int) string {
			if n == 1 {
				return "broken"
			}
			return "zero"
		},
		Model:  func(n int) goracle.Trace[bool] { return goracle.Trace[bool]{{Checkpoint: "answer", Value: n >= 1}} },
		Driver: func(n int, r *goracle.Recorder[bool]) error { r.Observe("answer", Allowed(n)); return nil },
	}
	switch os.Getenv("ORACLES_FIXTURE") {
	case "generated", "fixed":
		p.Histories = goracle.GeneratedHistories[int]{Arbitrary: func(tape *goracle.Tape) int { return tape.Intn(100) }, Runs: 20}
		p.Driver = func(n int, r *goracle.Recorder[bool]) error {
			if n < 5 {
				return errors.New("different failure")
			}
			r.Observe("answer", n < 7 || os.Getenv("ORACLES_FIXTURE") == "fixed")
			return nil
		}
	case "duplicate":
		p.Run(t)
	case "missing":
		p.ID = "renamed"
	case "reach":
		p.Histories = goracle.EnumeratedHistories[int]{Enumerated: []int{0}, States: []string{"limit"}}
	case "bad calibration", "wrong law", "inapplicable", "driver calibration":
		c := goracle.Calibration[int, bool]{Name: "invert", Law: "strict", History: "zero"}
		c.Corrupt = func(trace goracle.Trace[bool]) goracle.Trace[bool] {
			trace[0].Value = os.Getenv("ORACLES_FIXTURE") != "inapplicable"
			return trace
		}
		switch os.Getenv("ORACLES_FIXTURE") {
		case "bad calibration":
			c.Difference = "unrelated"
		case "wrong law":
			c.Law = "other"
		case "driver calibration":
			c.Corrupt = nil
			c.Driver = func(n int, r *goracle.Recorder[bool]) error { r.Observe("answer", true); return nil }
		}
		p.Calibrations = []goracle.Calibration[int, bool]{c}
	case "unstable":
		answer := false
		p.Driver = func(n int, r *goracle.Recorder[bool]) error {
			r.Observe("answer", answer)
			answer = !answer
			return nil
		}
	case "random":
		p.Histories = goracle.GeneratedHistories[int]{Arbitrary: func(*goracle.Tape) int { return 0 }, Runs: 1}
	case "broken":
		p.Driver = func(n int, r *goracle.Recorder[bool]) error {
			r.Observe("answer", Allowed(n))
			return errors.New("broken baseline")
		}
	case "sibling":
		p.Histories = goracle.EnumeratedHistories[int]{Enumerated: []int{0, 1}}
		p.Model = func(n int) goracle.Trace[bool] { return goracle.Trace[bool]{{Checkpoint: "answer", Value: false}} }
	case "weak":
		p.Check = func(int, goracle.Trace[bool], goracle.Trace[bool]) *goracle.Violation { return nil }
	case "blind":
		p.Histories = goracle.EnumeratedHistories[int]{Enumerated: []int{3}}
	case "once":
		p.Driver = func(n int, r *goracle.Recorder[bool]) error {
			if Allowed(n) {
				err := os.Mkdir(os.Getenv("ORACLES_MARKER"), 0700)
				if err != nil && !os.IsExist(err) {
					return err
				}
				r.Observe("answer", err == nil)
			} else {
				r.Observe("answer", false)
			}
			return nil
		}
	case "file":
		p.Owns = []string{"threshold.go"}
	case "crash":
		p.Driver = func(n int, r *goracle.Recorder[bool]) error {
			if Allowed(n) {
				panic("unexpected")
			}
			r.Observe("answer", false)
			return nil
		}
	}
	p.Run(t)
}

func TestOrdinary(t *testing.T) {
	if Allowed(0) {
		t.Error("zero admitted")
	}
}
