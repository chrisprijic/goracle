package goracle

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/route"
)

// A history fails with one of these errors. RunOne returns them; a unit
// reports them through its *testing.T.

// ViolationError is a decided violation of the law in one history.
type ViolationError struct {
	// Property is the property's ID.
	Property string
	// Law is the property's law, printed in full.
	Law Law
	// Violation is a copy of the accepted verdict, with Law normalized to
	// the checkpoint when the check left it empty.
	Violation Violation
	// History is the failing history's text: its data encoding, or, for a
	// generated history that is not data, a rendering that reads fields by
	// reflection and calls no method. At most 2,000 bytes, the ellipsis
	// included, cut on a rune boundary.
	History string
}

// Error prints the property, checkpoint and law, the statement, the
// difference, the values and where their encodings first differ when set,
// the history, the authority, the known limits and the cause.
func (e *ViolationError) Error() string {
	v := e.Violation
	var b strings.Builder
	fmt.Fprintf(&b, "%s violated at checkpoint %q", e.Property, v.Checkpoint)
	if v.Law != v.Checkpoint {
		fmt.Fprintf(&b, " (law: %s)", v.Law)
	}
	fmt.Fprintf(&b, ".\nLaw: %s\nDifference: %s\n", e.Law.Statement, v.Difference)
	if v.Values != nil {
		writeValues(&b, v.Values)
	}
	fmt.Fprintf(&b, "History: %s\nAuthority: %s\nKnown limits: %s", e.History, e.Law.Authority, e.Law.Limits)
	if v.Cause != nil {
		fmt.Fprintf(&b, "\nCause: %v", v.Cause)
	}
	return b.String()
}

// writeValues prints both sides of a comparison and marks the first byte
// where their encodings differ, which on one-line encodings is the diff.
// It compares the whole encodings, not the text shown, so it can say that
// a side has no encoding or that the difference lies past the cut.
func writeValues(b *strings.Builder, v *Values) {
	actual, expected := data.Display(v.Actual), data.Display(v.Expected)
	fmt.Fprintf(b, "Actual:   %s\nExpected: %s\n          ", actual, expected)
	a, errA := data.Encode(v.Actual)
	e, errE := data.Encode(v.Expected)
	n := 0
	for n < min(len(a), len(e)) && a[n] == e[n] {
		n++
	}
	for n > 0 && n < len(a) && !utf8.RuneStart(a[n]) {
		n--
	}
	shown := func(text string, enc []byte) bool { return len(text) == len(enc) || n < len(text)-len("…") }
	switch {
	case errA != nil || errE != nil:
		b.WriteString("a side has no encoding, so no first difference is marked\n")
	case bytes.Equal(a, e):
		fmt.Fprintf(b, "the encodings are equal; the values are a %T and a %T\n", v.Actual, v.Expected)
	case shown(actual, a) && shown(expected, e):
		fmt.Fprintf(b, "%s^ first difference\n", strings.Repeat(" ", utf8.RuneCount(a[:n])))
	default:
		fmt.Fprintf(b, "the encodings first differ at byte %d, past the text shown\n", n)
	}
}

// Unwrap returns Violation.Cause.
func (e *ViolationError) Unwrap() error { return e.Violation.Cause }

// ModelError is a model that panicked on a trace that a driver error cut
// short. A model must accept every prefix, so this is the model's defect,
// not a verdict about production. A model that panics on a whole trace is a
// setup error instead.
type ModelError struct {
	// Cut says what shortened the trace, such as "a driver error".
	Cut string
	// Observations counts the prefix the model received.
	Observations int
	// Cause is the model's failure, a *PanicError.
	Cause error
	// DriverError is the driver's error, often production's own, or nil.
	DriverError error
}

// Error names the prefix defect, quotes the driver's error when present and
// prints the model's panic.
func (e *ModelError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "the model panicked on a trace that %s cut short after %d observations. A model must accept any prefix of a trace.", e.Cut, e.Observations)
	if e.DriverError != nil {
		fmt.Fprintf(&b, " The driver's error: %v", e.DriverError)
	}
	if e.Cause != nil {
		fmt.Fprintf(&b, "\n%v", e.Cause)
	}
	return b.String()
}

// Unwrap returns Cause, then DriverError when present.
func (e *ModelError) Unwrap() []error {
	var errs []error
	for _, err := range []error{e.Cause, e.DriverError} {
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// DataError is a value outside the data domain: an observation, which fails
// its history after the driver returns, a draw, child, case, fixed or built
// history, which fails its unit or registration, a corruption's result, or
// a replay token. A value past the codec's depth limit is a setup error
// instead, as upstream treats an encoding limit.
type DataError struct {
	// Path locates the value with its role, and for an observation its
	// index and checkpoint, such as `observation 3 ("result").At` or
	// `case 2[1]`.
	Path string
	// Reason says why the part is not data. It never calls a method of the
	// value.
	Reason string
}

// Error prints the path and the reason.
func (e *DataError) Error() string {
	if e.Path == "" {
		return e.Reason
	}
	return e.Path + ": " + e.Reason
}

// PanicError is a panic the runner recovered from a callback.
type PanicError struct {
	// Phase names the callback: driver, resolve, model, check, predict,
	// reached, build, corrupt, label, draw, take back, shrink, describe,
	// custom, or clock for the function UseClock or ClockTest runs.
	Phase string
	// Value is the value passed to panic.
	Value any
	// Stack is runtime/debug.Stack taken in a defer on the panicking
	// goroutine, so it holds the panicking frames.
	Stack []byte
}

// Error prints the phase, the panic value and the stack. A string prints as
// is and an error through its Error method, unless that panics. Any other
// value prints as the runner prints a value that is not data, bounded and
// with cycles marked, so a value that holds itself cannot crash the report.
func (e *PanicError) Error() string {
	text := ""
	switch v := e.Value.(type) {
	case string:
		text = v
	case error:
		func() {
			defer func() {
				if recover() != nil {
					text = data.Inspect(v)
				}
			}()
			text = v.Error()
		}()
	default:
		text = data.Inspect(v)
	}
	return fmt.Sprintf("%s panicked: %s\n\n%s", e.Phase, text, e.Stack)
}

// Unwrap returns Value when it is an error.
func (e *PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}

// ReachError is a failed declared-state premise. It is a framework error
// about the property's declarations, not a verdict about production.
// Exactly one of Undeclared and Missing is nonempty.
type ReachError struct {
	// Property is the property's ID.
	Property string
	// History names the history, such as `fixed history "boundaries"`, or
	// "reach" for the enumerated reach unit.
	History string
	// Undeclared lists entered states outside a closed declared domain, the
	// first in reach order first.
	Undeclared []string
	// Missing lists the states the history was declared to enter and did
	// not, or, for the reach unit, the required states no case entered.
	Missing []string
	// Entered, beside Missing for one history, lists the states the history
	// entered, sorted.
	Entered []string
	// Counts, for the reach unit, are the declared states' counts.
	Counts map[string]int
}

// Error names the property, the history and the states.
func (e *ReachError) Error() string {
	if len(e.Undeclared) > 0 {
		s := fmt.Sprintf("%s: a history entered %q, which the property does not declare.", e.Property, e.Undeclared[0])
		if rest := e.Undeclared[1:]; len(rest) > 0 {
			s += fmt.Sprintf(" It also entered %q.", rest)
		}
		return s + "\nHistory: " + e.History
	}
	missing := strings.Join(e.Missing, ", ")
	if e.History == "reach" {
		return fmt.Sprintf("%s: no enumerated history entered %s. Every enumerated history runs, so a required state must be entered by at least one of them; a state that is only counted belongs in Measured. Reach: %s", e.Property, missing, countsText(e.Counts))
	}
	entered := strings.Join(e.Entered, ", ")
	if entered == "" {
		entered = "no declared state"
	}
	return fmt.Sprintf("%s: %s did not enter %s; it entered %s. A history must reach every state its declaration names.", e.Property, e.History, missing, entered)
}

// FailureEvidence is one failing history of a custom campaign.
type FailureEvidence struct {
	// Fingerprint is the marked law and checkpoint, or the type and message
	// of the primary error without any captured stack, as JSON.
	Fingerprint string
	// Trace is the history's description, taken before it ran.
	Trace string
	// Err is the failure.
	Err error
	// attempt numbers the Campaign.Run call that failed, from 1, and route
	// and rerun are the route and the command line of the plan in force
	// when it started.
	attempt int
	route   route.Route
	rerun   string
	// primary is the error the verdict and the printed failure come from,
	// and mark a copy of its *CheckpointError, if it has one, so a
	// change to Err changes no verdict.
	primary error
	mark    *CheckpointError
}

// FailureReport is a custom campaign's first failure and its last
// reproduction, with every reduction that failed another way, upstream's
// OracleFailureReport. Campaign.Run returns a snapshot: its slice is fresh
// and changing it changes nothing the runner keeps.
type FailureReport struct {
	// Original is the first failure, which fixes the fingerprint.
	Original FailureEvidence
	// Reduced is the last accepted reproduction, Original at first.
	Reduced FailureEvidence
	// NonReproducing lists every failure with another fingerprint, in the
	// order Campaign.Run kept them. A passing attempt adds nothing.
	NonReproducing []FailureEvidence
}

// Error prints upstream's message: the original fingerprint, the original
// and reduced traces, and the fingerprints of the rejected reductions
// (oracle-failure-fidelity.ts lines 71 to 77). When no later attempt
// reproduced the failure, it says so and prints the original trace only.
func (r *FailureReport) Error() string {
	s := fmt.Sprintf("Oracle reduction reproduced the original failure %s\nOriginal trace: %s\nReduced trace: %s", r.Original.Fingerprint, r.Original.Trace, r.Reduced.Trace)
	if r.Reduced.attempt == r.Original.attempt {
		s = fmt.Sprintf("No oracle reduction reproduced the original failure %s\nOriginal trace: %s", r.Original.Fingerprint, r.Original.Trace)
	}
	if len(r.NonReproducing) > 0 {
		fps := make([]string, len(r.NonReproducing))
		for i, f := range r.NonReproducing {
			fps[i] = f.Fingerprint
		}
		s += "\nNon-reproducing reductions: " + strings.Join(fps, "; ")
	}
	return s
}

// Unwrap returns the reduced error, then the original when a later attempt
// reproduced it. Rejected reductions are left out, so they cannot satisfy
// errors.As. Read NonReproducing for them.
func (r *FailureReport) Unwrap() []error {
	if r.Reduced.attempt == r.Original.attempt {
		return []error{r.Original.Err}
	}
	return []error{r.Reduced.Err, r.Original.Err}
}
