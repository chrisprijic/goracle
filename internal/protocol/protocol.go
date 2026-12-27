// Package protocol owns every environment variable name goracle reads or
// writes and the one log tag it prints. No other package spells a name.
//
// Two namespaces, one owner:
//
//   - Replay variables are for people: a failure prints them and a person
//     pastes them. Their names derive from the configured prefix, default
//     GORACLE: <prefix>_SEED, _PATH, _PROPERTY, _UNIT, _RUNS_MULTIPLIER,
//     _CALIBRATION, _REPLAY_WITNESS, _REPLAY_WITNESS_MODE.
//   - Tool variables are what the goracle command sets for a test binary or
//     a daemon it starts, or reads to find its cache, and the seed log tag
//     tooling reads. Their names are fixed whatever the prefix, as upstream
//     keeps ORACLE_MANIFEST and the ORACLE_SEED tag fixed, so the command
//     finds them before it knows a project's prefix.
package protocol

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
)

// DefaultPrefix is the replay prefix when neither the configuration nor the
// command names one. Upstream's is ORACLE; database clients already set
// ORACLE_PATH and ORACLE_HOME.
const DefaultPrefix = "GORACLE"

// Prefix is a validated replay prefix. The zero Prefix is DefaultPrefix.
type Prefix struct{ value string }

var upperName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// Resolve reconciles a configured prefix with the RunningPrefix the goracle
// command announced in env. Either alone wins; both must agree; neither
// gives DefaultPrefix. An empty value counts as unset, as for every Tool. A
// prefix is [A-Z][A-Z0-9_]*, and is reserved when <prefix>_<Key> equals a
// Tool name for any Key, as GORACLE_DRAWN does (GORACLE_DRAWN_SEED). Only
// the Tool constants count: SeedTag is a Tag, which occupies no environment
// name, so GORACLE itself is legal. An error is a plain reason the caller
// prefixes.
func Resolve(configured string, env func(name string) (string, bool)) (Prefix, error) {
	running, _ := env(string(RunningPrefix))
	if configured != "" && running != "" && configured != running {
		return Prefix{}, fmt.Errorf("the configured prefix %s differs from %s, which the goracle command set to %s", configured, RunningPrefix, running)
	}
	p := cmp.Or(configured, running, DefaultPrefix)
	if !upperName.MatchString(p) {
		return Prefix{}, fmt.Errorf("the prefix must be an upper-case name such as %s (letters, digits, and underscores, starting with a letter), not %q", DefaultPrefix, p)
	}
	for _, k := range keys {
		if name := Tool(p + "_" + string(k)); slices.Contains(Tools, name) {
			return Prefix{}, fmt.Errorf("the prefix %s is reserved, because %s is a variable the goracle command sets", p, name)
		}
	}
	return Prefix{p}, nil
}

// Key is the suffix of a replay variable.
type Key string

// The replay variables.
const (
	// Seed selects the campaign seed. Without a path it reseeds every random
	// unit and every test runs.
	Seed Key = "SEED"
	// Path selects one history: the draw, then shrink child indices.
	Path Key = "PATH"
	// Property selects the ID a path replays.
	Property Key = "PROPERTY"
	// Unit selects the random unit a generated path replays.
	Unit Key = "UNIT"
	// RunsMultiplier scales every campaign's base runs.
	RunsMultiplier Key = "RUNS_MULTIPLIER"
	// Calibration selects the fault a calibration replay runs.
	Calibration Key = "CALIBRATION"
	// ReplayWitness names the file a guarded replay's witness is appended to.
	ReplayWitness Key = "REPLAY_WITNESS"
	// ReplayWitnessMode is read and accepted for upstream compatibility; Go
	// has one completion mode.
	ReplayWitnessMode Key = "REPLAY_WITNESS_MODE"
)

var keys = []Key{Seed, Path, Property, Unit, RunsMultiplier, Calibration, ReplayWitness, ReplayWitnessMode}

// String returns the prefix itself, such as QUOTA.
func (p Prefix) String() string { return cmp.Or(p.value, DefaultPrefix) }

// Name returns the replay variable for k under p, such as QUOTA_SEED.
func (p Prefix) Name(k Key) string { return p.String() + "_" + string(k) }

// Tool is a fixed tool variable.
type Tool string

// The tool variables. Absent and empty both mean unset, so the command
// removes a variable it does not use instead of setting it empty.
const (
	// Manifest makes the run collect-only: each registration appends one
	// JSON line to this file and runs no history.
	Manifest Tool = "GORACLE_MANIFEST"
	// TargetFile limits collection to declarations in this test file.
	TargetFile Tool = "GORACLE_TARGET_FILE"
	// RunningPrefix announces the prefix the command used for the replay
	// variables it set.
	RunningPrefix Tool = "GORACLE_RUNNING_PREFIX"
	// DrawnSeed, exactly "true", marks the command's seed as drawn, so
	// random units keep route "random seed". Unset or "false" means the seed
	// was chosen; any other value fails the run.
	DrawnSeed Tool = "GORACLE_DRAWN_SEED"
	// WorkLimit cuts a unit whose instrumented work passes it, under law
	// "bounded work".
	WorkLimit Tool = "GORACLE_WORK_LIMIT"
	// EvidenceDir makes each unit write one evidence record there.
	EvidenceDir Tool = "GORACLE_EVIDENCE_DIR"
	// Replay is a saved-history token: run exactly the unit it names, once.
	Replay Tool = "GORACLE_REPLAY"
	// Mutant names the mutation an instrumented build switches on. Empty is
	// the unmodified program.
	Mutant Tool = "GORACLE_MUTANT"
	// GapsCache names the directory that holds goracle gaps' stored results
	// for every package. Unset, it is oracle-gaps in the user's cache
	// directory.
	GapsCache Tool = "GORACLE_GAPS_CACHE"
	// GapsDaemon marks a process goracle gaps started to serve as a
	// package's daemon. Its value is the package directory.
	GapsDaemon Tool = "GORACLE_GAPS_DAEMON"
	// GapsRun marks a check goracle gaps start launched. Its value is the
	// path of the run's log.
	GapsRun Tool = "GORACLE_GAPS_RUN"
)

// Tools lists every tool variable.
var Tools = []Tool{Manifest, TargetFile, RunningPrefix, DrawnSeed, WorkLimit, EvidenceDir, Replay, Mutant, GapsCache, GapsDaemon, GapsRun}

// Tag is a fixed tag that starts a line of a unit's test log.
type Tag string

// SeedTag starts the line logged at each seed selection: once per
// registration for a property, once per call for a custom campaign:
// GORACLE_SEED {"property":"spending","seed":123}.
const SeedTag Tag = "GORACLE_SEED"
