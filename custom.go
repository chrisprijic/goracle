package goracle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// Custom declares a property whose campaigns a foreign runner draws and
// shrinks itself, under the same selection, replay and evidence rules as a
// property. Run registers one subtest per unit. During a path replay of
// another ID every unit stands aside. During a path replay of this ID every
// main unit runs, as upstream's oracleReplayTest keeps it, and a fault
// unit runs only when the replay's calibration is its Fault. A saved
// replay token selects no custom unit. UNIT is not read.
type Custom struct {
	// ID follows the rules of ResolvedProperty.ID.
	ID string
	// Law is printed with a failure that AtCheckpoint marked.
	Law Law
	// Owns follows the rules of ResolvedProperty.Owns.
	Owns []string
	// Units are the campaigns, each selectable by name. There is at least
	// one, and every unit has a Run.
	Units []CustomUnit
}

// CustomUnit is one foreign campaign.
type CustomUnit struct {
	// Name is unique among the units after Go's name rewriting, such as
	// "random seed: generated".
	Name string
	// Fault, when set, makes the unit the calibration witness for that
	// fault: it runs in ordinary runs and during a path replay of the ID
	// whose calibration is Fault, and stands aside during every other path
	// replay. Its evidence stays on the calibration route, so its failure
	// never counts against production.
	Fault string
	// Run runs the campaign. ctx is cancelled at the unit's deadline, two
	// minutes after it starts. A returned error or a panic fails the unit.
	// After Run returns or panics, the runner finalizes from its own record
	// of the campaign: a failure that Campaign.Run kept fails the unit even
	// when Run returns nil, which is stronger than upstream's assert, and
	// prints after Run's error, as upstream prints its aggregate. Only an
	// error whose text equals the final report's is not repeated.
	Run func(ctx context.Context, c *Campaign) error
}

// Campaign is a custom unit's handle on selection, failure fidelity and
// replay. The runner allocates it before calling CustomUnit.Run and keeps
// its own reference to the state behind it, so a copy of the pointer shares
// that state and nothing a caller holds can replace it. It belongs to one
// CustomUnit.Run call and is safe for concurrent use. Its methods never
// hold a lock while user code runs.
type Campaign struct {
	state *campaign
}

// campaign is one CustomUnit.Run call's state. mu guards the fields below
// it.
type campaign struct {
	col *collection
	u   *unitState

	mu sync.Mutex
	// ended says the unit's Run returned, after which nothing is recorded.
	ended    bool
	attempts int
	// original and reduced are the first failure and its last
	// reproduction, and rejected every failure with another fingerprint.
	original, reduced *FailureEvidence
	rejected          []FailureEvidence
}

// errEnded is what Campaign.Run returns once its unit has ended.
var errEnded = errors.New("goracle: campaign used after its unit ended")

// Config returns the snapshot the collecting Run read.
func (c *Campaign) Config() RunConfig { return c.state.col.config }

// Run runs one history's body and keeps the campaign's first failure while
// the foreign runner shrinks it, as upstream's createOracleFailureFidelity
// does (oracle-failure-fidelity.ts lines 88 to 115). Each call is one
// attempt, numbered from 1, and counts one attempted history in the unit's
// evidence. describe renders the history before body runs. Nil renders its
// data encoding, or, for a history that is not data, a rendering that reads
// fields by reflection and calls no method. A panic in describe is returned
// as a *PanicError and records nothing, as upstream's description throws
// before its try. A panic in body is recovered with its stack.
//
// A failure is fingerprinted by the first error on its primary branch,
// which follows Unwrap() error and the first of Unwrap() []error: by law
// and checkpoint when it is a *CheckpointFailure, and otherwise by the
// failure's type and message, without any captured stack. Run returns nil
// for a pass, which records nothing, and for a failure with another
// fingerprint than the first, which it keeps, with every other such
// failure, as a non-reproducing reduction. It returns a *FailureReport for
// the first failure and for each reproduction, which becomes Reduced. The
// report is a snapshot, so changing it changes nothing the runner keeps.
// Past the unit's deadline Run starts no body and keeps no failure, and
// returns context.DeadlineExceeded. After the unit ends it records nothing
// and returns an error.
func (c *Campaign) Run(history any, describe func(any) string, body func() error) error {
	s := c.state
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return errEnded
	}
	s.attempts++
	n := s.attempts
	s.mu.Unlock()
	if describe == nil {
		describe = text
	}
	trace, err := guard("describe", func() string { return describe(history) })
	if err != nil {
		return err
	}
	if !s.u.begin(func() string { return trace }) {
		return context.DeadlineExceeded
	}
	failure, panicked := guard("custom", body)
	s.u.end()
	if panicked != nil {
		failure = panicked
	}
	if failure == nil {
		return nil
	}
	f := FailureEvidence{Fingerprint: fingerprint(failure), Trace: trace, Err: failure, attempt: n}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.ended:
		return errEnded
	case s.u.expired():
		return context.DeadlineExceeded
	case s.original == nil:
		s.original = &f
	case f.Fingerprint != s.original.Fingerprint:
		s.rejected = append(s.rejected, f)
		return nil
	}
	s.reduced = &f
	return s.report()
}

// report is the campaign's report, detached from its state. Call it with
// mu held and a failure kept.
func (s *campaign) report() *FailureReport {
	return &FailureReport{Original: *s.original, Reduced: *s.reduced, NonReproducing: slices.Clone(s.rejected)}
}

// text renders a history as Campaign.Run does when describe is nil.
func text(history any) string {
	if _, err := data.Encode(history); err != nil {
		return data.Inspect(history)
	}
	return data.Display(history)
}

// marked is the *CheckpointFailure on err's primary branch, or nil.
func marked(err error) *CheckpointFailure {
	for {
		switch e := err.(type) {
		case *CheckpointFailure:
			return e
		case interface{ Unwrap() []error }:
			errs := e.Unwrap()
			if len(errs) == 0 {
				return nil
			}
			err = errs[0]
		case interface{ Unwrap() error }:
			err = e.Unwrap()
		default:
			return nil
		}
	}
}

// fingerprint is upstream's primaryFingerprint (oracle-failure-fidelity.ts
// lines 38 to 50) in its JSON form. An unmarked failure's message leaves
// out the stack of a *PanicError it holds, so the same panic reached by
// another path reproduces.
func fingerprint(err error) string {
	parts := []string{"comparison", "", ""}
	if cf := marked(err); cf != nil {
		parts[1], parts[2] = cf.Law, cf.Checkpoint
	} else {
		msg := err.Error()
		if p, ok := errors.AsType[*PanicError](err); ok && len(p.Stack) > 0 {
			msg = strings.ReplaceAll(msg, string(p.Stack), "")
		}
		parts = []string{"unmarked", fmt.Sprintf("%T", err), msg}
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(parts)
	return strings.TrimSuffix(b.String(), "\n")
}

// AtCheckpoint runs a synchronous comparison and marks its error or panic
// with law and checkpoint, upstream's atOracleCheckpoint, so a custom
// campaign keeps that identity while it shrinks. A panic is kept as a
// *PanicError inside the mark. Only the comparison belongs inside:
// production called inside compare would turn a production panic into a
// comparison failure.
func AtCheckpoint(law, checkpoint string, compare func() error) error {
	err, panicked := guard("check", compare)
	if panicked != nil {
		err = panicked
	}
	if err == nil {
		return nil
	}
	return &CheckpointFailure{Law: law, Checkpoint: checkpoint, Cause: err}
}

// CheckpointFailure is a custom comparison's failure, marked by
// AtCheckpoint.
type CheckpointFailure struct {
	// Law names the comparison's promise.
	Law string
	// Checkpoint names the point of comparison.
	Checkpoint string
	// Cause is the comparison's error or recovered panic.
	Cause error
}

// Error prints the law, the checkpoint and the cause, as upstream's
// OracleCheckpointFailure does.
func (e *CheckpointFailure) Error() string {
	return fmt.Sprintf("%s at %s: %v", e.Law, e.Checkpoint, e.Cause)
}

// Unwrap returns Cause.
func (e *CheckpointFailure) Unwrap() error { return e.Cause }

// collect checks d in upstream's order, as far as a custom declaration
// has one, and builds its units with the replay selection in force.
func (d Custom) collect(col *collection, as reflect.Type) (*registration, error) {
	if as != reflect.TypeFor[Custom]() && as != reflect.TypeFor[*Custom]() {
		return nil, fmt.Errorf("goracle: unknown declaration %v", as)
	}
	if err := col.declare(d.ID, d.Owns); err != nil {
		return nil, err
	}
	if len(d.Units) == 0 {
		return nil, fmt.Errorf("%s: a custom declaration needs at least one unit", d.ID)
	}
	line := manifestLine{ID: d.ID, Authority: d.Law.Authority, Owns: d.Owns}
	for i, cu := range d.Units {
		if cu.Run == nil {
			return nil, fmt.Errorf("%s: unit %d (%q) has no Run", d.ID, i, cu.Name)
		}
		line.Units = append(line.Units, manifested{cu.Name, cu.Fault})
	}
	if err := col.manifest(line); err != nil {
		return nil, err
	}
	r := col.config.replay
	units := make([]unit, len(d.Units))
	for i, cu := range d.Units {
		units[i] = unit{raw: cu.Name}
		if cu.Fault != "" {
			units[i].route = route.Calibration
		}
		switch {
		case col.config.saved != nil, r.Path != "" && r.Property != d.ID:
		case r.Path != "" && cu.Fault != "" && r.Calibration != cu.Fault:
		default:
			units[i].run = func(t *testing.T, u *unitState) error { return d.run(col, t, u, cu) }
		}
	}
	if err := distinct(d.ID, units); err != nil {
		return nil, err
	}
	record := evidence.Record{
		Key: evidence.Key{File: col.file}, Prefix: col.prefix, Property: d.ID, Owns: d.Owns, Comparison: "custom",
		Authority: d.Law.Authority, Statement: d.Law.Statement, Limits: d.Law.Limits,
	}
	return &registration{id: d.ID, units: units, record: record}, nil
}

// run runs cu as the unit u and finalizes it from the campaign's own
// record, as upstream's assert does (oracle-failure-fidelity.ts lines 117
// to 135), whatever Run returned.
func (d Custom) run(col *collection, t *testing.T, u *unitState, cu CustomUnit) error {
	s := &campaign{col: col, u: u}
	err, panicked := guard("custom", func() error { return cu.Run(u.ctx, &Campaign{s}) })
	if panicked != nil {
		err = panicked
	}
	s.mu.Lock()
	s.ended = true
	u.histories = s.attempts
	var report *FailureReport
	if s.reduced != nil {
		report = s.report()
	}
	s.mu.Unlock()
	if report != nil {
		if cf := marked(report.Reduced.Err); cf != nil {
			u.verdict = &ViolationError{Property: d.ID, Law: d.Law, History: report.Reduced.Trace,
				Violation: Violation{Law: cf.Law, Checkpoint: cf.Checkpoint, Difference: fmt.Sprint(cf.Cause)}}
		} else {
			_, u.deadlock = errors.AsType[*ClockDeadlockError](report.Reduced.Err)
		}
		if err == nil || err.Error() == report.Error() {
			err = report
		} else {
			err = fmt.Errorf("%w\n%w", err, report)
		}
		if u.verdict != nil {
			err = fmt.Errorf("%w\nLaw: %s\nAuthority: %s\nKnown limits: %s", err, d.Law.Statement, d.Law.Authority, d.Law.Limits)
		}
	}
	if err == nil {
		return nil
	}
	name := t.Name()
	return fmt.Errorf("%w\n%s", err, evidence.NewCommand(nil, evidence.Pattern(name[:strings.LastIndexByte(name, '/')]), col.file).Lines("Rerun"))
}
