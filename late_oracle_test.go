// A probe call that comes after its history ended belongs to no history, so
// it fails the test that ran the history, and production goes on.
//
// Say asking for a price also starts a goroutine that refreshes the cache, and
// nobody waits for it. The history has been judged when that goroutine looks
// in the cache.
//
//	go refresh() // one late look    → the test fails with one report, and refresh finishes
//	go refresh() // two late looks   → two reports, whatever each one says
//	go refresh() // another probe    → nothing, since no state is tied to it
//	go refresh() // after a timeout  → nothing, since the driver never got to wait for it
//	go refresh() // after its test   → the process stops with the report, since no test is left to fail
//
// The driver runs this test binary again, with TestLateCalls making the calls,
// and reads what it printed.
//
// Limits: up to three calls, one after the other, from the test's own
// goroutine, after a history that RunOne ran.
package goracle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/probe"
)

// lateCalls are probe calls that come after their history ended.
type lateCalls struct {
	Probe string
	Calls int
	// After is how the history, or its test, ended.
	After string
}

const (
	afterTheDriver    = "the driver returned"
	duringTheCheck    = "the driver returned, while the history was judged"
	afterAnError      = "the driver failed"
	afterATimeout     = "the history timed out"
	afterTheTest      = "the test ended"
	lateCallsEnv      = "LATE_CALLS"
	lateCallPrinted   = "production went on"
	lateCallRecovered = "production recovered"
)

func everyLateCalls() (cases []lateCalls) {
	for _, after := range []string{afterTheDriver, duringTheCheck, afterAnError, afterATimeout, afterTheTest} {
		for _, name := range []string{tiedStates[0].probe, "prices#network"} {
			for calls := 1; calls <= 3; calls++ {
				cases = append(cases, lateCalls{name, calls, after})
			}
		}
	}
	return cases
}

// A lateReport is what came of the calls.
type lateReport struct {
	// Reports counts the messages about a late call, Continued the calls that
	// returned to production, and Recovered those that panicked there.
	Reports, Continued, Recovered int
	// Test is "pass", "fail", or "stopped" when the process did not finish.
	Test string
}

func expectedLateReport(l lateCalls) lateReport {
	switch {
	case l.Probe != tiedStates[0].probe, l.After == afterATimeout:
		return lateReport{0, l.Calls, 0, "pass"}
	case l.After == afterTheTest:
		return lateReport{1, 0, 0, "stopped"}
	}
	return lateReport{l.Calls, l.Calls, 0, "fail"}
}

// lateReportOf runs TestLateCalls in a process of its own.
func lateReportOf(ctx context.Context, l lateCalls) (lateReport, error) {
	calls, err := json.Marshal(l)
	if err != nil {
		return lateReport{}, err
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLateCalls$")
	// Under the race detector, a process sleeps for a second before it exits.
	cmd.Env = append(cleanEnv(), "GORACE=atexit_sleep_ms=0", lateCallsEnv+"="+string(calls))
	out, err := cmd.CombinedOutput()
	if exit := (*exec.ExitError)(nil); err != nil && !errors.As(err, &exit) {
		return lateReport{}, err
	}
	printed := string(out)
	report := lateReport{
		Reports:   strings.Count(printed, "was called after its history's driver returned"),
		Continued: strings.Count(printed, lateCallPrinted),
		Recovered: strings.Count(printed, lateCallRecovered),
		Test:      "stopped",
	}
	switch cmd.ProcessState.ExitCode() {
	case 0:
		report.Test = "pass"
	case 1:
		report.Test = "fail"
	}
	return report, nil
}

// makeLateCalls runs a history whose driver leaves the calls behind, and then
// makes them. Every second one says that the history entered the state.
func makeLateCalls(t *testing.T, l lateCalls) {
	var history context.Context
	makeCalls := func() {
		for i := range l.Calls {
			func() {
				defer func() {
					if recover() != nil {
						fmt.Println(lateCallRecovered)
					}
				}()
				probe.Report(history, l.Probe, i%2 == 1)
				fmt.Println(lateCallPrinted)
			}()
		}
	}
	p := Property[int, Trace]{
		ID:        "late",
		Histories: Generated[int]{Arbitrary: gen.Constant(0), Measured: []State{{Name: tiedStates[0].name, Probe: tiedStates[0].probe}}},
		Model: func(int, Trace) Trace {
			if l.After == duringTheCheck {
				makeCalls()
			}
			return nil
		},
		Predict: func(int) map[string]bool { return nil },
		Driver: func(ctx context.Context, _ int, _ Observe) error {
			history = ctx
			switch l.After {
			case afterAnError:
				return errors.New("connection reset")
			case afterATimeout:
				ctx.Value(windowKey{}).(*window).unit.timeOut()
			}
			return nil
		},
		Check: Exact[int],
	}
	run := func(t *testing.T) {
		err := p.RunOne(t, 0)
		if passes := l.After != afterAnError && l.After != afterATimeout; (err == nil) != passes {
			// A failure would look like that of a late call.
			panic(fmt.Sprint("the history itself went wrong: ", err))
		}
	}
	if l.After == afterTheTest {
		t.Run("ended", run)
	} else {
		run(t)
	}
	if l.After != duringTheCheck {
		makeCalls()
	}
}

func TestLateProbeCalls(t *testing.T) {
	Run(t, Property[lateCalls, Trace]{
		ID: "runner.agreement-late",
		Law: Law{
			Statement: "Each call of a state's probe after its history's driver returned or failed fails the history's test with one report, whatever the call says, and returns to production without a panic there. " +
				"It does not change how the history is judged. " +
				"When that test has ended, the first such call stops the process with the report. " +
				"A call of another probe, and any call after the history timed out, changes nothing.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "Up to three calls, one after the other, from the test's own goroutine, after a history that RunOne ran.",
		},
		Owns:      []string{"window.go#window.report"},
		Histories: Enumerated[lateCalls]{Cases: everyLateCalls()},
		Label:     func(l lateCalls) string { return fmt.Sprintf("%d of %s after %s", l.Calls, l.Probe, l.After) },
		Model:     func(l lateCalls, _ Trace) Trace { return Trace{{"late", expectedLateReport(l)}} },
		Driver: func(ctx context.Context, l lateCalls, observe Observe) error {
			report, err := lateReportOf(ctx, l)
			if err == nil {
				observe("late", report)
			}
			return err
		},
		Check: Exact[lateCalls],
		Calibrations: []Calibration[lateCalls]{
			lateFault("only the first call is reported", lateCalls{tiedStates[0].probe, 2, afterTheDriver}, lateReport{1, 2, 0, "fail"}),
			lateFault("a call that says false is dropped", lateCalls{tiedStates[0].probe, 1, afterTheDriver}, lateReport{0, 1, 0, "pass"}),
			lateFault("the call panics in production", lateCalls{tiedStates[0].probe, 1, afterTheDriver}, lateReport{0, 0, 1, "pass"}),
			lateFault("any late call stops the process", lateCalls{tiedStates[0].probe, 1, afterTheDriver}, lateReport{1, 0, 0, "stopped"}),
			lateFault("another probe's call counts", lateCalls{"prices#network", 1, afterTheDriver}, lateReport{1, 1, 0, "fail"}),
		},
	})
}

// lateFault is a runner that gives the wrong report for the calls.
func lateFault(name string, calls lateCalls, wrong lateReport) Calibration[lateCalls] {
	return Calibration[lateCalls]{Name: name, History: At(slices.Index(everyLateCalls(), calls)), Law: "late", Fault: alwaysReports[lateCalls](wrong)}
}
