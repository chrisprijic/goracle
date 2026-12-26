package goracle

import (
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// Config is a project's oracle configuration, passed as a value. It installs
// nothing process-wide. The zero Config accepts every ID under the prefix the
// goracle command announces, or GORACLE without one. Keep a package-level
// Config value and call its Run in each test.
//
// Each Run reads the environment into its own immutable snapshot, so two
// Configs with different prefixes select independently. Under the goracle
// command every Config must use the command's prefix.
type Config struct {
	// EnvPrefix prefixes every replay variable: <prefix>_SEED, _PATH,
	// _PROPERTY, _UNIT, _RUNS_MULTIPLIER, _CALIBRATION, _REPLAY_WITNESS and
	// _REPLAY_WITNESS_MODE. It is an upper-case letter followed by
	// upper-case letters, digits and underscores, and no <prefix>_<name> may
	// equal a goracle tool variable (GORACLE_DRAWN fails: GORACLE_DRAWN_SEED
	// is the tool's). Empty adopts the goracle command's prefix, or GORACLE.
	// A nonempty prefix that differs from the command's fails.
	EnvPrefix string
	// Registry lists the IDs the project's oracles may name. Nil accepts
	// every ID, a non-nil empty list accepts none, and a duplicate fails.
	Registry []string
	// RetiredVariables are names an earlier version read. Their presence in
	// the environment fails the run, because a command that still sets one
	// would run every campaign and appear to pass.
	RetiredVariables []string
}

// RunConfig is a validated, immutable snapshot of one configuration and
// environment. Obtain it from Config.Read or Config.Parse.
type RunConfig struct {
	prefix protocol.Prefix
	// registry is nil when every ID is accepted.
	registry   map[string]bool
	multiplier int
	replay     Replay
	// saved is the token GORACLE_REPLAY holds, if it holds one.
	saved *evidence.Token
	// manifest is the file a collect-only run appends each declaration to,
	// target the one test file whose Run calls register anything, and
	// evidence the directory each unit writes its record to. Each is empty
	// when unset.
	manifest, target, evidence string
	// workLimit cuts a unit that keeps evidence once its work passes it.
	// Zero is none.
	workLimit uint64
	// fixedSeed says the selected seed was chosen, not drawn by the goracle
	// command, so a random unit that runs it is on the fixed seed route.
	fixedSeed bool
	// firstFailure says the run is a mutant's run of goracle gaps, where a
	// failing campaign unit does not shrink: one failing history is enough
	// for a kill, as upstream's __oracleFirstFailure decides.
	firstFailure bool
	// witness is the file a replayed unit appends its witness to, empty
	// for none.
	witness string
}

// Replay is a replay selection: upstream's OracleReplayConfig plus the
// requested calibration.
type Replay struct {
	// Seed is the selected campaign seed. A pointer, because zero is a valid
	// seed and nil means draw a fresh one.
	Seed *uint64
	// Path is a colon-separated list of decimal indices, each fitting an
	// int: the draw, then the shrink child taken at each step. Empty
	// selects no path replay. A path comes with a seed and a property.
	Path string
	// Property is the ID a path replay selects.
	Property string
	// Unit is the raw name of the random unit a generated path replays,
	// such as "random seed: generated", compared with each unit's raw name
	// as is. Nil when the variable is absent, which differs from present
	// and empty. Only a generated property reads it.
	Unit *string
	// Calibration names the fault a custom witness unit replays.
	Calibration string
	// env says Read took this selection from the process environment, so
	// a campaign plan built from it follows the environment while Seed
	// still holds the environment's seed.
	env bool
}

// Read validates the configuration and reads the process environment into an
// immutable snapshot, in this order: the prefix and registry, retired
// variables, the runs multiplier, GORACLE_DRAWN_SEED, then the goracle
// command's tool variables and the GORACLE_REPLAY token, then seed, path,
// property and unit presence, the seed, the path, the property and its
// registration. A replay variable that is set but empty counts as set, and
// an empty tool variable counts as unset. The seed it reads is declared
// fixed unless GORACLE_DRAWN_SEED is true, and Parse declares none.
func (c Config) Read() (RunConfig, error) {
	r, err := c.read(os.LookupEnv)
	// Only the process environment declares its seed fixed, as upstream's
	// readOracleRunConfig does.
	r.fixedSeed = r.replay.Seed != nil && os.Getenv(string(protocol.DrawnSeed)) != "true"
	r.replay.env = true
	return r, err
}

// Parse validates the configuration and reads env instead of the process
// environment, under the same rules. Parse(nil) only validates the
// configuration and its registry.
func (c Config) Parse(env map[string]string) (RunConfig, error) {
	return c.read(func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	})
}

// maxMultiplier is upstream's Number.isSafeInteger limit, or the largest
// int where that is smaller.
const maxMultiplier = min(1<<53-1, math.MaxInt)

// read is upstream's readRunConfig: the first failure wins.
func (c Config) read(lookup func(string) (string, bool)) (RunConfig, error) {
	prefix, err := protocol.Resolve(c.EnvPrefix, lookup)
	if err != nil {
		return RunConfig{}, fmt.Errorf("goracle: %w", err)
	}
	r := RunConfig{prefix: prefix, multiplier: 1}
	if c.Registry != nil {
		r.registry = make(map[string]bool, len(c.Registry))
		for _, id := range c.Registry {
			if r.registry[id] {
				return RunConfig{}, fmt.Errorf("goracle: duplicate oracle property: %s", id)
			}
			r.registry[id] = true
		}
	}
	name := prefix.Name
	var retired []string
	for _, v := range c.RetiredVariables {
		if _, ok := lookup(v); ok {
			retired = append(retired, v)
		}
	}
	if len(retired) > 0 {
		//lint:ignore ST1005 upstream's exact text, which people search for
		return RunConfig{}, fmt.Errorf("Retired oracle replay variables are set: %s. Use %s, %s, %s, and %s to select a replay, and %s to scale run counts.",
			strings.Join(retired, ", "), name(protocol.Seed), name(protocol.Path), name(protocol.Property), name(protocol.Unit), name(protocol.RunsMultiplier))
	}
	if v, ok := lookup(name(protocol.RunsMultiplier)); ok {
		m, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil || m < 1 || m > maxMultiplier {
			return RunConfig{}, fmt.Errorf("%s must be a positive integer", name(protocol.RunsMultiplier))
		}
		r.multiplier = int(m)
	}
	if v, _ := lookup(string(protocol.DrawnSeed)); v != "" && v != "true" && v != "false" {
		return RunConfig{}, fmt.Errorf(`%s must be "true" or "false"`, protocol.DrawnSeed)
	}
	r.manifest, _ = lookup(string(protocol.Manifest))
	r.target, _ = lookup(string(protocol.TargetFile))
	r.evidence, _ = lookup(string(protocol.EvidenceDir))
	mutant, _ := lookup(string(protocol.Mutant))
	r.firstFailure = mutant != ""
	if v, _ := lookup(string(protocol.WorkLimit)); v != "" {
		if r.workLimit, err = strconv.ParseUint(v, 10, 64); err != nil {
			return RunConfig{}, fmt.Errorf("%s must be a whole number of operations", protocol.WorkLimit)
		}
	}
	if v, _ := lookup(string(protocol.Replay)); v != "" {
		tok, err := evidence.ParseToken(v)
		if err != nil {
			return RunConfig{}, fmt.Errorf("%s: %w", protocol.Replay, err)
		}
		r.saved = &tok
	}
	r.replay.Calibration, _ = lookup(name(protocol.Calibration))
	r.witness, _ = lookup(name(protocol.ReplayWitness))
	seed, hasSeed := lookup(name(protocol.Seed))
	path, hasPath := lookup(name(protocol.Path))
	property, hasProperty := lookup(name(protocol.Property))
	unit, hasUnit := lookup(name(protocol.Unit))
	requires := func(a, b protocol.Key) error { return fmt.Errorf("%s requires %s", name(a), name(b)) }
	if !hasSeed {
		switch {
		case hasPath:
			return RunConfig{}, requires(protocol.Path, protocol.Seed)
		case hasProperty:
			return RunConfig{}, requires(protocol.Property, protocol.Path)
		case hasUnit:
			return RunConfig{}, requires(protocol.Unit, protocol.Property)
		}
		return r, nil
	}
	n, err := parseSeed(seed)
	if err != nil {
		return RunConfig{}, fmt.Errorf("%s must be an integer", name(protocol.Seed))
	}
	r.replay.Seed = &n
	if !hasPath {
		switch {
		case hasProperty:
			return RunConfig{}, requires(protocol.Property, protocol.Path)
		case hasUnit:
			return RunConfig{}, requires(protocol.Unit, protocol.Property)
		}
		return r, nil
	}
	if strings.TrimSpace(path) == "" {
		return RunConfig{}, fmt.Errorf("%s must be non-empty", name(protocol.Path))
	}
	if _, err := parsePath(path); err != nil {
		return RunConfig{}, fmt.Errorf("%s must contain colon-separated nonnegative integers", name(protocol.Path))
	}
	if strings.TrimSpace(property) == "" {
		return RunConfig{}, requires(protocol.Path, protocol.Property)
	}
	if err := r.CheckRegistered(property); err != nil {
		return RunConfig{}, err
	}
	if r.saved != nil {
		return RunConfig{}, errors.New("goracle: a saved replay and a path replay cannot run together")
	}
	r.replay.Path, r.replay.Property = path, property
	if hasUnit {
		r.replay.Unit = &unit
	}
	return r, nil
}

// parseSeed reads trimmed decimal with an optional sign, from -2^63 to
// 2^64-1. A negative seed maps to the uint64 of the same bits.
func parseSeed(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "-") {
		n, err := strconv.ParseInt(s, 10, 64)
		return uint64(n), err
	}
	return strconv.ParseUint(strings.TrimPrefix(s, "+"), 10, 64)
}

// selectSeed returns seed, or a fresh one when seed is nil, and logs the
// selection's GORACLE_SEED line for id to t, as upstream's
// oracleCampaignSeed prints it.
func selectSeed(t *testing.T, id string, seed *uint64) uint64 {
	var n uint64
	if seed != nil {
		n = *seed
	} else {
		var b [8]byte
		crand.Read(b[:])
		n = binary.LittleEndian.Uint64(b[:])
	}
	line, _ := json.Marshal(struct {
		Property string `json:"property"`
		Seed     uint64 `json:"seed"`
	}{id, n})
	fmt.Fprintf(t.Output(), "%s %s\n", protocol.SeedTag, line)
	return n
}

// parsePath reads a path's segments, each a decimal without a sign that
// fits an int.
func parsePath(path string) ([]int, error) {
	var steps []int
	for s := range strings.SplitSeq(path, ":") {
		n, err := strconv.ParseUint(s, 10, strconv.IntSize-1)
		if err != nil {
			return nil, err
		}
		steps = append(steps, int(n))
	}
	return steps, nil
}

// Replay returns the selection, with its own copies of the seed and unit.
// A selection that Read took from the environment follows it in
// Campaign.RandomParameters while Seed still holds the environment's seed,
// drawn or not.
func (r RunConfig) Replay() Replay {
	c := r.replay
	if c.Seed != nil {
		seed := *c.Seed
		c.Seed = &seed
	}
	if c.Unit != nil {
		unit := *c.Unit
		c.Unit = &unit
	}
	return c
}

// SkipsReplay is upstream's oracleReplaySkips and oracleReplayTest for a
// test outside Run. It checks every ID against the registry, then reports
// whether a path replay is active and selects none of ids; with no ids, any
// path replay. A caller skips with t.Skip when it returns true.
func (r RunConfig) SkipsReplay(ids ...string) (bool, error) {
	for _, id := range ids {
		if err := r.CheckRegistered(id); err != nil {
			return false, err
		}
	}
	return r.replay.Path != "" && !slices.Contains(ids, r.replay.Property), nil
}

// Runs scales base by the runs multiplier, failing on overflow. Runs(1) is
// the multiplier itself.
func (r RunConfig) Runs(base int) (int, error) {
	n := base * r.multiplier
	if base != 0 && n/base != r.multiplier {
		return 0, fmt.Errorf("%d runs times %s %d does not fit in an int", base, r.prefix.Name(protocol.RunsMultiplier), r.multiplier)
	}
	return n, nil
}

// CheckRegistered fails for an ID outside a configured registry, upstream's
// assertRegisteredOracleProperty.
func (r RunConfig) CheckRegistered(id string) error {
	if r.registry != nil && !r.registry[id] {
		return fmt.Errorf("unknown oracle property: %s", id)
	}
	return nil
}
