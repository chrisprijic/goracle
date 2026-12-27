package goracle

import (
	"cmp"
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
// main unit runs, and a fault unit runs only when the replay's calibration
// is its Fault. A saved replay token selects no custom unit. UNIT is not
// read.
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
	// nil, and prints after Run's error.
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
	// drawn is the last seed drawn for a plan that GORACLE_SEED would set.
	// planned says the runner built a plan. loose says that two plans used
	// different seeds, that one used a seed GORACLE_SEED did not set, or
	// that a history failed before any plan.
	drawn          *uint64
	planned, loose bool
	attempts       int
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

// RegisterRoute names the route of the histories that start after it. A Run
// before any RegisterRoute runs on no route and earns no mutation credit. A
// history keeps the route in force when it started, so work cut short while
// its body runs counts on that route even when the body registers another.
// Histories on two routes must not run at once: a cut cannot tell them
// apart. In a fault unit it changes nothing, since that unit's evidence
// stays on the calibration route. After the unit ends it does nothing.
// Foreign production code may receive the method value c.RegisterRoute as a
// route.Register, importing only the route package.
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

// Parameters returns the scaled plan for this ID: RandomParameters with
// base runs times the runs multiplier, and the selection Config().Replay().
// It fails only when the scaled runs do not fit in an int.
func (c *Campaign) Parameters(base int) (route.Parameters, error) {
	config := c.Config()
	runs, err := config.Runs(base)
	if err != nil {
		return route.Parameters{}, err
	}
	return c.RandomParameters(runs, config.Replay()), nil
}

// RandomParameters returns an unscaled plan from an explicit selection and
// logs the selection's GORACLE_SEED line. A nil Seed draws a fresh seed and
// ignores Path and Property, so the plan stays a random campaign of runs
// histories. Replay{Seed: &n} runs n as a random seed. A path applies only
// with a seed and when the selection's property is this ID, and then the
// plan runs that one history. Building parameters registers no route.
//
// A selection from Config().Replay() whose seed is unchanged follows the
// environment, and runs a seed the environment chose as a fixed seed. A
// failure prints a Rerun line that sets the environment's seed, path and
// runs multiplier again, or the seed such a selection drew when the
// environment set none. The line says that the rerun may draw other
// histories when a plan used any other seed, since the runner may choose
// that one anew, and when the runner built no plan before the failure.
func (c *Campaign) RandomParameters(runs int, replay Replay) route.Parameters {
	s := c.state
	seed := selectSeed(s.u.out, s.id, replay.Seed)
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if follows && env == nil {
		s.loose = s.loose || s.drawn != nil
		s.drawn = new(seed) // the caller may change the plan it gets
	} else if env == nil || seed != *env {
		s.loose = true
	}
	s.planned = true
	return p
}

// rerun is a line that runs the declaration's subtest again as it ran: at
// the seed, the path and the runs multiplier of the environment. When the
// environment set no seed, it is the last one drawn, as of the kept failure
// if there is one. A path replay's line names the prefix in force, which
// goracle replay announces for it. It announces none for a Rerun line,
// which names the prefix the Config reads then. Call it with mu held.
func (s *campaign) rerun() string {
	drawn := s.drawn
	if s.reduced != nil {
		drawn = s.reduced.drawn
	}
	config := s.col.config
	replay := config.replay
	label, prefix := "Rerun", s.col.prefix
	if replay.Path != "" {
		label, prefix = "Replay", config.prefix.String()
	}
	var env []evidence.Setting
	set := func(k protocol.Key, value string, quote bool) {
		env = append(env, evidence.Setting{Name: prefix + "_" + string(k), Value: value, Quote: quote})
	}
	if seed := cmp.Or(replay.Seed, drawn); seed != nil {
		set(protocol.Seed, strconv.FormatUint(*seed, 10), false)
	}
	if replay.Path != "" {
		set(protocol.Path, replay.Path, false)
		set(protocol.Property, s.id, true)
		if replay.Calibration != "" {
			set(protocol.Calibration, replay.Calibration, true)
		}
	}
	if config.multiplier > 1 {
		set(protocol.RunsMultiplier, strconv.Itoa(config.multiplier), false)
	}
	line := evidence.NewCommand(env, s.pattern, s.col.file).Lines(label)
	if s.loose || !s.planned {
		line = fmt.Sprintf("%s_%s may not set every seed of this campaign, so the rerun may draw other histories.\n%s", prefix, protocol.Seed, line)
	}
	return line
}

// RecordReplay records a completed run for a guarded replay. It appends a
// witness with this unit's test file, test name and unit name only during a
// path replay of this ID, in a main unit whose campaign has run a history,
// when actual's seed and path are the selection's, and before the unit's
// deadline. completed counts the finished comparisons, and a path replay
// finishes one. A failed write is printed to standard error and never fails
// the unit. After the unit ends it does nothing.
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

// WithFixedHistories adds examples to a plan: Runs grows by their count, so
// they never displace a random history, except on a path replay, which
// stays at one history. The owner runs example i at draw index i. It fails
// when Runs would not fit in an int.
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
// campaign's failure. The first failure fixes the fingerprint, so it
// reproduces itself, and each later failure with that fingerprint becomes
// the reduced failure. A pass, a failure with another fingerprint, which
// the campaign keeps as a non-reproducing reduction, a history past the
// unit's deadline and a call after the unit ended reproduce nothing. The
// runner keeps the report and fails the unit with it once CustomUnit.Run
// returns, so a runner that wants an error writes its own:
//
//	if c.Run(h, nil, body) {
//		return fmt.Errorf("history %v fails", h)
//	}
//
// Each call is one attempt and counts one attempted history in the unit's
// evidence. describe renders the history before body runs. Nil renders its
// data encoding, or, for a history that is not data, a rendering that
// reads fields by reflection and calls no method. A panic in describe
// reaches the caller before body runs. A panic in body is recovered with
// its stack and fails the history. Past the unit's deadline Run starts no
// body.
//
// A failure's primary error is the first member of a join, again and
// again, also below a wrapper. The failure is fingerprinted by law and
// checkpoint when a *CheckpointError is on the primary error's branch,
// which follows Unwrap() error and the first of Unwrap() []error, and
// otherwise by the primary error's type and message, without any captured
// stack. The verdict and the printed failure come from the primary error
// too, so a secondary error, such as one cleanup adds, changes none of
// them.
func (c *Campaign) Run(history any, describe func(any) string, body func() error) (reproduces bool) {
	s := c.state
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return false
	}
	s.attempts++
	s.live++
	on := s.route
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
	if failure != nil {
		mark, cause := primary(failure)
		f = &failureEvidence{fingerprint: fingerprint(mark, cause), trace: trace, text: fmt.Sprint(cause), deadlock: deadlocked(mark, cause), route: on}
		if mark != nil {
			f.violation = &Violation{Law: mark.Law, Checkpoint: mark.Checkpoint, Difference: fmt.Sprint(mark.Cause)}
		}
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
	s.loose = s.loose || !s.planned
	f.drawn = s.drawn
	s.reduced = f
	// A route earns its own verdict, so a failure kept on one route is
	// never credited to another.
	if f.violation != nil && s.u.early != nil && !slices.Contains(s.verdicts, on) {
		s.verdicts = append(s.verdicts, on)
		s.u.early(f.violation, on)
	}
	s.u.find(s.report() + "\n" + s.rerun())
	return true
}

// report is upstream's OracleFailureReport message for the kept failure:
// the original fingerprint, the original and reduced traces, and the
// fingerprints of the rejected reductions. When no later attempt reproduced
// the failure, it says so and prints the original trace only. Call it with
// mu held and a failure kept.
func (s *campaign) report() string {
	o, r := s.original, s.reduced
	text := fmt.Sprintf("No oracle reduction reproduced the original failure %s\nOriginal trace: %s", o.fingerprint, o.trace)
	if r != o {
		text = fmt.Sprintf("Oracle reduction reproduced the original failure %s\nOriginal trace: %s\nReduced trace: %s", o.fingerprint, o.trace, r.trace)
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
// primaryFingerprint does: at a join its first member, again and again. A
// Go join often sits below a %w wrapper, whose text holds every member's,
// so a wrapper does not stop the search. mark is the *CheckpointError on
// that error's branch, which follows Unwrap() error and the first of
// Unwrap() []error, or nil.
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
	if err := distinct(d.ID, units, false); err != nil {
		return nil, err
	}
	record := evidence.Record{
		Key: evidence.Key{File: col.file}, Prefix: col.prefix, Property: d.ID, Owns: d.Owns, Comparison: "custom",
		Authority: d.Law.Authority, Statement: d.Law.Statement, Limits: d.Law.Limits,
	}
	return &registration{id: d.ID, timeout: d.Timeout, units: units, record: record}, nil
}

// run runs cu as the unit u and finalizes it from the campaign's own
// record, as upstream's assert does, whatever Run returned.
func (d Custom) run(col *collection, t *testing.T, u *unitState, cu CustomUnit) error {
	name := t.Name()
	s := &campaign{col: col, u: u, id: d.ID, fault: cu.Fault != "", pattern: evidence.Pattern(name[:strings.LastIndexByte(name, '/')]), route: u.route}
	err := apart("custom", errRunnerExit, func() error { return cu.Run(u.ctx, &Campaign{s}) })
	s.mu.Lock()
	s.ended = true
	u.histories, u.route = s.attempts, s.route
	rerun, reduced, label := s.rerun(), s.reduced, "Reduced"
	var report string
	if reduced != nil {
		report = s.report()
		if reduced == s.original {
			label = "Original"
		}
	}
	s.mu.Unlock()
	u.deadlock = deadlocked(primary(err))
	if reduced != nil {
		u.deadlock, u.route = reduced.deadlock, reduced.route
		if reduced.violation != nil {
			u.verdict = &ViolationError{Property: d.ID, Law: d.Law, History: reduced.trace, Violation: *reduced.violation}
		}
		if err == nil {
			err = errors.New(report)
		} else {
			err = fmt.Errorf("%w\n%s", err, report)
		}
		err = fmt.Errorf("%w\n%s failure: %s", err, label, reduced.text)
		if u.verdict != nil {
			err = fmt.Errorf("%w\nLaw: %s\nAuthority: %s\nKnown limits: %s", err, d.Law.Statement, d.Law.Authority, d.Law.Limits)
		}
	}
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w\n%s", err, rerun)
}

// deadlocked reports whether a failure is a deadlock of the campaign's own
// clock, from what primary picked. A campaign has no driver, so that clock
// is a ClockTest, whose deadlock names no unit. One that names a unit came
// from a property the campaign ran with RunOne. A ClockTest around the
// campaign returns its deadlock from CustomUnit.Run, after every history
// passed.
func deadlocked(mark *CheckpointError, cause error) bool {
	e, ok := errors.AsType[*ClockDeadlockError](cause)
	return ok && mark == nil && e.unit == nil
}
