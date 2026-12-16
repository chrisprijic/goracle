package goracle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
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
	// Timeout is the wall-clock limit of each unit, one deadline taken at
	// the unit's entry. Zero means 120 seconds and a negative value, such as
	// NoTimeout, means none. Past the limit Campaign.Run starts no body and
	// keeps no failure, and the unit fails after its CustomUnit.Run
	// returns, with the failure the campaign kept before it and its Rerun
	// line. When the limit passes while a body runs, the unit writes a
	// notice naming the history to standard error at once. Go cannot stop a
	// goroutine, so go test -timeout is the hard stop.
	Timeout time.Duration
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
	// Run runs the campaign on a goroutine of its own. ctx is cancelled
	// at the unit's deadline, Custom.Timeout after it starts. A returned
	// error or a panic fails the unit, and so does a t.FailNow, even on
	// the enclosing test, which ends only Run's goroutine. After Run
	// ends, the runner finalizes from its own record of the campaign: a
	// failure that Campaign.Run kept fails the unit even when Run returns
	// nil, which is stronger than upstream's assert, and prints after
	// Run's error, as upstream prints its aggregate.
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
	col   *collection
	u     *unitState
	id    string
	fault bool
	// pattern selects the declaration's subtest, which a failure's command
	// line runs again.
	pattern string

	mu sync.Mutex
	// ended says the unit's Run returned, after which nothing is recorded.
	ended bool
	// route is the route in force: the last one registered, or the
	// unit's own until then. verdicts are the routes an early verdict
	// names.
	route    route.Route
	verdicts []route.Route
	// rerun is the command line of the plan in force, the last one built,
	// which a failure in a history that starts under it prints.
	rerun    string
	attempts int
	// live counts the Run calls that have captured their route and not
	// returned. The active record keeps the route in force at the last
	// moment it was zero.
	live int
	// ran says a body returned, so the campaign judged a history.
	ran bool
	// original and reduced are the first failure and its last
	// reproduction, the same one until a later attempt reproduces it, and
	// rejected holds the fingerprint of every failure with another one.
	original, reduced *failureEvidence
	rejected          []string
}

// Config returns the snapshot the collecting Run read.
func (c *Campaign) Config() RunConfig { return c.state.col.config }

// RegisterRoute names the route of the histories that start after it, as
// upstream's oracleRoute does per campaign. A Run before any RegisterRoute
// runs on no route and earns no mutation credit. A history keeps the route
// in force when it started, so work cut short while its body runs counts
// on that route even when the body registers another. Upstream has one
// current route, so histories on two routes must not run at once: a cut
// cannot tell them apart. In a fault unit it changes nothing, since that
// unit's evidence stays on the calibration route. After the unit ends it
// does nothing. Foreign production code may receive the method value
// c.RegisterRoute as a route.Register, importing only the route package.
func (c *Campaign) RegisterRoute(source route.Route) {
	s := c.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fault {
		return
	}
	s.route = source
	s.publish()
}

// publish names the route in force in the unit's active record, unless a
// history still runs on the one it names. Call it with mu held.
func (s *campaign) publish() {
	if s.live == 0 && !s.ended && s.u.reroute != nil {
		s.u.reroute(s.route)
	}
}

// Parameters returns the scaled plan for this ID, as upstream's
// oraclePropertyOptions does: RandomParameters with base runs times the
// runs multiplier, and the selection Config().Replay(). It fails only when
// the scaled runs do not fit in an int.
func (c *Campaign) Parameters(base int) (route.Parameters, error) {
	config := c.Config()
	runs, err := config.Runs(base)
	if err != nil {
		return route.Parameters{}, err
	}
	return c.RandomParameters(runs, config.Replay()), nil
}

// RandomParameters returns an unscaled plan from an explicit selection, as
// upstream's oracleRandomParameters does (oracle-config.ts lines 205 to
// 252), and logs the selection's GORACLE_SEED line. A nil Seed draws a
// fresh seed and ignores Path and Property, so the plan stays a random
// campaign of runs histories. Replay{Seed: &n} runs n as a random seed. A
// path applies only with a seed and when the selection's property is this
// ID, and then the plan runs that one history. Building parameters
// registers no route.
//
// A selection from Config().Replay() whose seed is unchanged follows the
// environment. It runs a seed the environment chose as a fixed seed, and
// a failure in a history that starts under the plan prints a Rerun line
// that sets the plan's seed, as GORACLE_SEED under the Config's prefix.
// Every line also sets a runs multiplier above 1.
// During a path replay that line is a Replay line that also sets the path,
// the ID and any calibration, so it replays the same history. Under any
// other plan the line sets nothing, and when the caller's selection held
// no seed it says that the rerun may draw other histories, as it does
// before the first plan.
func (c *Campaign) RandomParameters(runs int, replay Replay) route.Parameters {
	s := c.state
	seed := selectSeed(s.u.t, s.id, replay.Seed)
	p := route.Parameters{Seed: &seed, Runs: runs}
	config := s.col.config
	env := config.replay.Seed
	follows := replay.env && (replay.Seed == nil && env == nil || replay.Seed != nil && env != nil && *replay.Seed == *env)
	if follows && config.fixedSeed {
		p = p.DeclareFixedSeed(seed)
	}
	if replay.Seed != nil && replay.Path != "" && replay.Property == s.id {
		p.Runs, p.Path = 1, replay.Path
	}
	name := config.prefix.Name
	set := []evidence.Setting{{Name: name(protocol.Seed), Value: strconv.FormatUint(seed, 10)}}
	var line string
	switch {
	case follows && p.Path != "":
		set = append(set, evidence.Setting{Name: name(protocol.Path), Value: p.Path}, evidence.Setting{Name: name(protocol.Property), Value: s.id, Quote: true})
		if replay.Calibration != "" {
			set = append(set, evidence.Setting{Name: name(protocol.Calibration), Value: replay.Calibration, Quote: true})
		}
		line = s.command("Replay", true, set...)
	case follows:
		line = s.command("Rerun", true, set...)
	default:
		line = s.command("Rerun", replay.Seed != nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rerun = line
	return p
}

// command is a line that runs the declaration's subtest again with set
// and the runs multiplier in force, which a late history needs to run
// again, under label. Unless pinned, nothing it sets selects the campaign's seed,
// so it says that the rerun may draw other histories.
func (s *campaign) command(label string, pinned bool, set ...evidence.Setting) string {
	config := s.col.config
	if config.multiplier > 1 {
		set = append(set, evidence.Setting{Name: config.prefix.Name(protocol.RunsMultiplier), Value: strconv.Itoa(config.multiplier)})
	}
	line := evidence.NewCommand(set, s.pattern, s.col.file).Lines(label)
	if !pinned {
		line = fmt.Sprintf("This campaign takes no seed from %s, so the rerun may draw other histories.\n%s", config.prefix.Name(protocol.Seed), line)
	}
	return line
}

// RecordReplay records a completed run for a guarded replay, as upstream's
// recordOracleReplay does (oracle-replay-witness.ts lines 81 to 102). It
// appends a witness with this unit's test file, test name and unit name
// only during a path replay of this ID, in a main unit whose campaign has
// run a history, when actual's seed and path are the selection's, and
// before the unit's deadline. completed counts the finished comparisons,
// and a path replay finishes one. A failed write is printed to standard
// error and never fails the unit. After the unit ends it does nothing.
func (c *Campaign) RecordReplay(actual route.Parameters, completed int, failed bool) {
	s := c.state
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.col.config.replay
	if s.ended || s.fault || !s.ran || r.Path == "" || r.Property != s.id || actual.Seed == nil || *actual.Seed != *r.Seed || actual.Path != r.Path {
		return
	}
	seed := *actual.Seed
	s.u.seed, s.u.path = &seed, actual.Path
	s.col.witness(s.u.t, s.u, completed, failed)
}

// WithFixedHistories adds examples to a plan, as upstream's
// withOracleFixedHistories does (oracle-config.ts lines 260 to 274): Runs
// grows by their count, so they never displace a random history, except
// on a path replay, which stays at one history. The owner runs example i
// at draw index i. It fails when Runs would not fit in an int.
func WithFixedHistories[H any](p route.Parameters, examples []H) (route.Parameters, error) {
	if p.Path != "" {
		return p, nil
	}
	if p.Runs > math.MaxInt-len(examples) {
		return p, fmt.Errorf("%d runs and %d examples do not fit in an int", p.Runs, len(examples))
	}
	p.Runs += len(examples)
	return p, nil
}

// Run runs one history's body and reports whether it reproduces the
// campaign's failure, as upstream's createOracleFailureFidelity does
// (oracle-failure-fidelity.ts lines 88 to 115). The first failure fixes
// the fingerprint, so it reproduces itself, and each later failure with
// that fingerprint becomes the reduced failure. A pass, a failure with
// another fingerprint, which the campaign keeps as a non-reproducing
// reduction, a history past the unit's deadline and a call after the unit
// ended reproduce nothing. The runner keeps the report and fails the unit
// with it once CustomUnit.Run returns, so a runner that wants an error
// writes its own:
//
//	if c.Run(h, nil, body) {
//		return fmt.Errorf("history %v fails", h)
//	}
//
// Each call is one attempt and counts one attempted history in the unit's
// evidence. describe renders the history before body runs. Nil renders its
// data encoding, or, for a history that is not data, a rendering that
// reads fields by reflection and calls no method. A panic in describe
// reaches the caller before body runs, as upstream's description throws
// before its try. A panic in body is recovered with its stack and fails
// the history. Past the unit's deadline Run starts no body.
//
// A failure's primary error is the first member of a join, again and
// again, also below a wrapper, as upstream takes an aggregate's first
// error. The failure is fingerprinted by law and checkpoint when a
// *CheckpointError is on the primary error's branch, which follows
// Unwrap() error and the first of Unwrap() []error, and otherwise by the
// primary error's type and message, without any captured stack. The
// verdict and the printed failure come from the primary error too, so a
// secondary error, such as one cleanup adds, changes none of them.
func (c *Campaign) Run(history any, describe func(any) string, body func() error) (reproduces bool) {
	s := c.state
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return false
	}
	s.attempts++
	s.live++
	on, rerun := s.route, s.rerun
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.live--
		s.publish()
	}()
	if describe == nil {
		describe = text
	}
	trace := describe(history)
	if !s.u.begin(func() string { return trace }) {
		return false
	}
	failure, panicked := guard("custom", body)
	s.u.end()
	if panicked != nil {
		failure = panicked
	}
	var f *failureEvidence
	var mark *CheckpointError
	if failure != nil {
		var p error
		mark, p = primary(failure)
		f = &failureEvidence{fingerprint: fingerprint(mark, p), trace: trace, err: failure, route: on, rerun: rerun}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ran = true
	switch {
	case f == nil, s.ended, s.u.expired():
		return false
	case s.original == nil:
		s.original = f
	case f.fingerprint != s.original.fingerprint:
		s.rejected = append(s.rejected, f.fingerprint)
		return false
	}
	s.reduced = f
	// A route earns its own verdict, so a failure kept on one route is
	// never credited to another.
	if mark != nil && s.u.early != nil && !slices.Contains(s.verdicts, on) {
		s.verdicts = append(s.verdicts, on)
		s.u.early(&Violation{Law: mark.Law, Checkpoint: mark.Checkpoint}, on)
	}
	s.u.find(s.report() + "\n" + f.rerun)
	return true
}

// report is upstream's OracleFailureReport message for the kept failure
// (oracle-failure-fidelity.ts lines 71 to 77): the original fingerprint,
// the original and reduced traces, and the fingerprints of the rejected
// reductions. When no later attempt reproduced the failure, it says so and
// prints the original trace only. Call it with mu held and a failure kept.
func (s *campaign) report() string {
	o, r := s.original, s.reduced
	text := fmt.Sprintf("Oracle reduction reproduced the original failure %s\nOriginal trace: %s\nReduced trace: %s", o.fingerprint, o.trace, r.trace)
	if r == o {
		text = fmt.Sprintf("No oracle reduction reproduced the original failure %s\nOriginal trace: %s", o.fingerprint, o.trace)
	}
	if len(s.rejected) > 0 {
		text += "\nNon-reproducing reductions: " + strings.Join(s.rejected, "; ")
	}
	return text
}

// text renders a history as Campaign.Run does when describe is nil.
func text(history any) string {
	b, err := data.Encode(history)
	if err != nil {
		return data.Inspect(history)
	}
	return data.Cap(b)
}

// primary picks the error that ended a failed run, as upstream's
// primaryFingerprint does (oracle-failure-fidelity.ts lines 38 to 50): at
// a join its first member, again and again. A Go join often sits below a
// %w wrapper, whose text holds every member's, so a wrapper does not stop
// the search. mark is the *CheckpointError on that error's branch, which
// follows Unwrap() error and the first of Unwrap() []error, or nil.
func primary(err error) (mark *CheckpointError, p error) {
	p = err
	for {
		switch e := err.(type) {
		case *CheckpointError:
			return e, p
		case interface{ Unwrap() []error }:
			errs := e.Unwrap()
			if len(errs) == 0 {
				return nil, p
			}
			err = errs[0]
			p = err
		case interface{ Unwrap() error }:
			err = e.Unwrap()
		default:
			return nil, p
		}
	}
}

// fingerprint is upstream's primaryFingerprint in its JSON form, from
// what primary picked. An unmarked failure's message leaves out the stack
// of a *PanicError it holds, so the same panic reached by another path
// reproduces.
func fingerprint(mark *CheckpointError, p error) string {
	parts := []string{"comparison", "", ""}
	if mark != nil {
		parts[1], parts[2] = mark.Law, mark.Checkpoint
	} else {
		msg := p.Error()
		if pe, ok := errors.AsType[*PanicError](p); ok && len(pe.Stack) > 0 {
			msg = strings.ReplaceAll(msg, string(pe.Stack), "")
		}
		parts = []string{"unmarked", fmt.Sprintf("%T", p), msg}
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
	return &CheckpointError{Law: law, Checkpoint: checkpoint, Cause: err}
}

// CheckpointError is a custom comparison's failure, marked by
// AtCheckpoint.
type CheckpointError struct {
	// Law names the comparison's promise.
	Law string
	// Checkpoint names the point of comparison.
	Checkpoint string
	// Cause is the comparison's error or recovered panic.
	Cause error
}

// Error prints the law, the checkpoint and the cause, as upstream's
// OracleCheckpointFailure does.
func (e *CheckpointError) Error() string {
	return fmt.Sprintf("%s at %s: %v", e.Law, e.Checkpoint, e.Cause)
}

// Unwrap returns Cause.
func (e *CheckpointError) Unwrap() error { return e.Cause }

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
	return &registration{id: d.ID, timeout: d.Timeout, units: units, record: record}, nil
}

// run runs cu as the unit u and finalizes it from the campaign's own
// record, as upstream's assert does (oracle-failure-fidelity.ts lines 117
// to 135), whatever Run returned.
func (d Custom) run(col *collection, t *testing.T, u *unitState, cu CustomUnit) error {
	name := t.Name()
	s := &campaign{col: col, u: u, id: d.ID, fault: cu.Fault != "", pattern: evidence.Pattern(name[:strings.LastIndexByte(name, '/')]), route: u.route}
	s.rerun = s.command("Rerun", false)
	err := apart("custom", errRunnerExit, func() error { return cu.Run(u.ctx, &Campaign{s}) })
	s.mu.Lock()
	s.ended = true
	u.histories, u.route = s.attempts, s.route
	rerun, reduced, label := s.rerun, s.reduced, "Reduced"
	var report string
	if reduced != nil {
		report, rerun = s.report(), reduced.rerun
		if reduced == s.original {
			label = "Original"
		}
	}
	s.mu.Unlock()
	mark, cause := primary(err)
	if reduced != nil {
		mark, cause = primary(reduced.err)
		u.route = reduced.route
		if mark != nil {
			u.verdict = &ViolationError{Property: d.ID, Law: d.Law, History: reduced.trace,
				Violation: Violation{Law: mark.Law, Checkpoint: mark.Checkpoint, Difference: fmt.Sprint(mark.Cause)}}
		}
		if err == nil {
			err = errors.New(report)
		} else {
			err = fmt.Errorf("%w\n%s", err, report)
		}
		err = fmt.Errorf("%w\n%s failure: %v", err, label, cause)
		if u.verdict != nil {
			err = fmt.Errorf("%w\nLaw: %s\nAuthority: %s\nKnown limits: %s", err, d.Law.Statement, d.Law.Authority, d.Law.Limits)
		}
	}
	if err == nil {
		return nil
	}
	// A campaign has no driver, so its own clock is a ClockTest, whose
	// deadlock names no unit. One that names a unit came from a property
	// the campaign ran with RunOne. A ClockTest around the campaign returns
	// its deadlock from CustomUnit.Run, after every history passed.
	e, ok := errors.AsType[*ClockDeadlockError](cause)
	u.deadlock = ok && mark == nil && e.unit == nil
	return fmt.Errorf("%w\n%s", err, rerun)
}
