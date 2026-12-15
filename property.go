package goracle

import (
	"context"
	"time"
)

// Law is one promise and where it comes from. A failure prints all three
// fields. A law has no name of its own: a violation names the law it broke,
// and a calibration names the law that must reject its fault.
type Law struct {
	// Statement is the promise, stated so that a reader could predict an
	// observation without reading production. Lint requires it nonempty;
	// the runner does not check it, as upstream types it only as a string.
	Statement string
	// Authority cites the contract section or the dated maintainer decision
	// behind the promise. Lint requires it nonempty.
	Authority string
	// Limits says what this property does not establish. Lint requires it
	// nonempty.
	Limits string
}

// Observation is one recorded public fact at the checkpoint where the
// contract owes it.
type Observation struct {
	// Checkpoint names the public boundary, such as "response". The string
	// values at checkpoint "reach" name declared states by default.
	Checkpoint string
	// Value is data (docs/data.md). Observe stores a copy taken at the call.
	// The copy shares error values held in interfaces, which are immutable
	// by contract; everything else is a deep copy. Different checkpoints may
	// carry values of different types.
	Value any
}

// Trace is the observations of one history in recording order, repeated
// checkpoints included. Model, Check and Reached each receive their own
// copy.
type Trace []Observation

// Observe records value at checkpoint. A driver receives one per history.
//
// It is safe for concurrent use from any goroutine; concurrent observations
// are ordered by lock acquisition. It never panics for bad data: the first
// value that is not data latches a *DataError that fails the history after
// the driver returns, whatever the driver recovers, and later calls record
// nothing. A value past the codec's limits latches a framework-limit setup
// error the same way. A call after the driver returned panics at the call
// site, because the driver must join every goroutine it starts, unless the
// unit's wall timeout has already passed; then the call is ignored.
type Observe func(checkpoint string, value any)

// Driver runs one plan through production and records what the contract
// exposes. It decides nothing. Its error, or its panic kept as a *PanicError
// with the panicking goroutine's stack, is the driver error: it fails the
// history as a setup error unless the trace recorded before it already
// violates the law at a recorded checkpoint, in which case that violation
// decides with the driver error as its Cause.
//
// ctx carries the history's probe window, so production that calls
// probe.Report must receive ctx or a context derived from it. ctx is
// cancelled when the unit's Timeout passes, and the unit still waits for the
// driver to return. A driver releases what it created and joins every
// goroutine it started before it returns.
type Driver[P any] func(ctx context.Context, plan P, observe Observe) error

// Property is the common spelling, where a history is its own plan. H is the
// history type and E is the model's answer.
type Property[H, E any] = ResolvedProperty[H, H, E]

// ResolvedProperty checks histories H, run as plans P, against answers E.
// Declare it as a literal and treat it as immutable: the runner reads it and
// never changes it.
type ResolvedProperty[H, P, E any] struct {
	// ID names the property in failures, the manifest and replay. It is
	// not empty or blank, and is unique among the declarations of one Run
	// call; lint checks uniqueness across the test package. It may hold any
	// character: its subtest name is escaped as a unit name is. With a
	// Config.Registry it must be registered.
	ID string
	// Law is the promise the check enforces.
	Law Law
	// Owns lists the production code this oracle answers for: a file
	// relative to the package ("quota.go") or a declaration in it
	// ("quota.go#Quota.Spend"). Run requires a nonempty list, as upstream
	// requires an array of strings; an empty entry and the quality of each
	// entry are lint's, which also requires a literal list of string
	// literals because the gap check reads it statically.
	Owns []string
	// Histories is the one source of histories: an Enumerated or a
	// Generated. Required.
	Histories Histories[H]
	// Label names an enumerated history's unit. Nil names it by the data
	// encoding of the history. A name may be empty; it is unique among the
	// property's units after Go's subtest name rewriting, and never "reach"
	// or "determinism". Label runs once per case, right after that case's
	// encoding check, on a borrowed case it must not change. A generated
	// source ignores Label, as upstream reads it only for cases.
	Label func(history H) string
	// Resolve turns a history into its plan, once per execution, after
	// shrinking; determinism resolves once and records the plan twice. A
	// data history arrives as a fresh copy. A generated history that is
	// not data arrives borrowed and read-only, as upstream's ReadonlyHistory,
	// so a driver that changes its plan resolves a fresh one. Nil is the
	// identity, which is legal only when H and P are the same type;
	// otherwise the property is rejected. A resolver derives identity from
	// explicit indices or keys, never from pointer equality inside a data
	// history, which a replay token does not keep.
	Resolve func(history H) P
	// Model gives the expected answer of a plan. It may read the inputs the
	// driver recorded in the trace, never production's outputs. It must
	// accept every prefix: a model that panics on a trace that a driver
	// error cut short fails the history with a *ModelError. Required.
	Model func(plan P, trace Trace) E
	// Driver runs one plan through production. Required.
	Driver Driver[P]
	// Check judges the recorded checkpoints against the answer, first in
	// trace order and completeness last, and returns nil to pass. It must
	// fail an empty or truncated trace that the answer does not allow.
	// Exact[P] is a complete check for a model that returns a Trace.
	// Required.
	Check func(plan P, observations Trace, expected E) *Violation
	// Predict says from the plan alone whether the history enters each
	// probe-bound state. A missing key predicts false. Required exactly when
	// the source declares a probe-bound state.
	Predict func(plan P) map[string]bool
	// Reached names the declared states a history entered. Nil reads every
	// value at checkpoint "reach": a string names a state as is, and any
	// other value names the state spelled by its data encoding, such as 3 or
	// {"Kind":"hit"}. No String or Error method runs. A probe-bound state's
	// reach comes from Predict and its probe instead, on every history,
	// violating ones included.
	Reached func(plan P, trace Trace, expected E) []string
	// Calibrations are faults the check must reject, each under its law.
	Calibrations []Calibration[P]
	// Timeout is the wall-clock limit of each unit, one deadline taken at
	// the unit's entry. Zero means 120 seconds and a negative value, such as
	// NoTimeout, means none. Past the limit the unit starts no new work,
	// commits no later result, and fails after its driver returns. When the
	// limit passes while a driver runs, the unit writes a notice naming the
	// history to standard error at once. Go cannot stop a goroutine, so go
	// test -timeout is the hard stop.
	Timeout time.Duration
	// Work sets the property's relative cost law for the gap check. Its
	// zero value sets none.
	Work Work
}

// Work is a cost law: under the gap check, a mutant whose instrumented work
// in one of this property's units exceeds Ratio times the unmodified code's
// work fails that unit under law "work bound". Calibration units and units
// whose work followed a timer or opaque operation are not judged.
type Work struct {
	// Ratio is zero for no bound, or a finite number of at least 1 read to
	// the hundredth.
	Ratio float64
}

// NoTimeout, as ResolvedProperty.Timeout, sets no wall-clock limit. Any
// negative duration means the same.
const NoTimeout time.Duration = -1
