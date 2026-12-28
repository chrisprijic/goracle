package goracle

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A replayCase is a run of two pretend properties, "pretend" and "other", under
// variables that somebody typed.
type replayCase struct {
	Prefix string // the Config's EnvPrefix
	// Elsewhere says that the variables have another prefix.
	Elsewhere bool
	Retired   bool // An older version's variable is set.
	// The variables, or nil for one that is not set.
	Seed, Path, Property, Unit *string
	Listed                     bool // "pretend" lists its cases.
	// Mistake is one that "pretend" has, and that goracle looks for last.
	Mistake bool
	// Breaks and SmallerBreaks are those of the campaign.
	Breaks        int
	SmallerBreaks bool
}

func (c replayCase) env() map[string]string {
	prefix := c.Prefix
	if c.Elsewhere {
		prefix = map[string]string{"GORACLE": "QUOTA", "QUOTA": "GORACLE"}[c.Prefix]
	}
	env := map[string]string{}
	if c.Retired {
		env["OLD_SEED"] = ""
	}
	for name, value := range map[string]*string{"SEED": c.Seed, "PATH": c.Path, "PROPERTY": c.Property, "UNIT": c.Unit} {
		if value != nil {
			env[prefix+"_"+name] = *value
		}
	}
	return env
}

// streams is the campaign that "pretend" runs when it lists no cases. seed is
// the run's, or nil.
func (c replayCase) streams(seed *uint64) streamCase {
	return streamCase{
		Runs: 3, Multiplier: 1, Bases: 2, DrawnBases: 1, Built: []*int{nil}, FixedSeeds: []uint64{1}, Seed: seed,
		Breaks: c.Breaks, SmallerBreaks: c.SmallerBreaks,
	}
}

// A replayReport is the first problem of the variables, or what loads and runs.
type replayReport struct {
	Problem  string
	Problems []string // of the properties
	Runs     []string // the units that run, or "all of them"
	// Replayed is what the one unit runs, and Fails says that it fails, when a
	// path selects it.
	Replayed []place
	Fails    bool
	// Lines are the Replay lines of the units of "pretend" that fail, when no path
	// selects one.
	Lines map[string]replayLineReport
}

// A replayLineReport is what a Replay line selects, and a run with it.
type replayLineReport struct {
	Selects  string
	Base     string // the drawn base that the failure names, if it does
	Runs     []string
	Replayed []place
	Fails    bool
	Same     bool // It fails with the same counterexample.
}

var (
	anyPrefixReplay  = regexp.MustCompile(`(?m)^Replay.*?(\w+)_SEED\W+(\d+).*?(\w+)_PATH\W+([\d:]+).*?(\w+)_PROPERTY\W+(\w+).*?(\w+)_UNIT\W+([\w: ]+)`)
	counterexampleIn = regexp.MustCompile(`(?m)^Counterexample: .*$`)
	drawnBaseIn      = regexp.MustCompile(`(?m)^Drawn base: history (\d+) is base (\d+) of constructed history "([^"]*)" drawn from the run's random seed (\d+) .*, not from seed (\d+)\..* replay this history on the base commit: .* file it with its full history, or find its issue, and do not block on it\.`)
)

func replayOfRun(t *testing.T, c replayCase) (report replayReport, err error) {
	run, err := c.load(t, c.env(), c.seed(), map[numbered]place{})
	report = replayReport{Problem: run.problem, Problems: run.problems, Runs: run.runs}
	if err != nil || run.problem != "" {
		return report, err
	}
	if len(run.units) == 1 {
		ran, failure, err := run.replay(t)
		report.Replayed, report.Fails = ran, failure != nil
		return report, err
	}
	if c.Listed || !slices.Equal(run.runs, []string{"all of them"}) {
		return report, nil
	}

	report.Lines = map[string]replayLineReport{}
	r := run.stream
	r.learn(1, false)
	for _, u := range run.units {
		if !strings.HasPrefix(u.raw, "fixed seed ") && !strings.HasPrefix(u.raw, "random seed: ") {
			continue
		}
		_, failure := r.runUnit(t, u.raw, u.run)
		for _, seed := range r.printedSeeds() {
			r.seed = seed
			r.learn(seed, true)
		}
		if failure == nil {
			continue
		}
		seedName := func(seed string) string {
			if seed == fmt.Sprint(r.seed) {
				return r.seedAt(r.seed, true, 0)
			}
			return seed
		}
		found := anyPrefixReplay.FindStringSubmatch(failure.Error())
		if found == nil {
			return report, failure
		}
		line := replayLineReport{Selects: selects(seedName(found[2]), found[4], found[8])}
		if base := drawnBaseIn.FindStringSubmatch(failure.Error()); base != nil {
			line.Base = fmt.Sprintf("base %s, %s of %s at %s, not %s", base[1], base[2], base[3], seedName(base[4]), base[5])
		}
		again, err := c.load(t, map[string]string{
			found[1] + "_SEED": found[2], found[3] + "_PATH": found[4], found[5] + "_PROPERTY": found[6], found[7] + "_UNIT": found[8],
		}, r.Seed, r.places)
		if err != nil {
			return report, err
		}
		line.Runs = again.runs
		if len(again.units) == 1 {
			ran, same, err := again.replay(t)
			if err != nil {
				return report, err
			}
			line.Replayed, line.Fails = ran, same != nil
			first := counterexampleIn.FindString(failure.Error())
			line.Same = same != nil && first != "" && counterexampleIn.FindString(same.Error()) == first
		}
		report.Lines[u.raw] = line
	}
	return report, nil
}

// A replayRun is one process.
type replayRun struct {
	seed     *uint64
	stream   *streamRunner // of "pretend", or of the property that a path selects
	problem  string
	problems []string
	runs     []string
	units    []unit // the ones that run, without those of "other" in a run of all
}

// load loads both properties. named is the seed that somebody typed, or nil when
// the run drew it: see streamCase.seedAt.
func (c replayCase) load(t *testing.T, env map[string]string, named *uint64, places map[numbered]place) (run replayRun, err error) {
	config, err := Config{EnvPrefix: c.Prefix, Registry: []string{"pretend", "other"}, RetiredVariables: []string{"OLD_SEED"}}.Parse(env)
	if err != nil {
		run.problem = err.Error()
		return run, nil
	}
	run.seed = config.replay.Seed
	run.stream = &streamRunner{streamCase: c.streams(named), id: "pretend", places: places}
	pretend := run.stream.property()
	if c.Mistake {
		source := pretend.Histories.(Generated[numbered])
		source.Fixed = append(source.Fixed, FixedHistory[numbered]{Name: "a_fixed_one", History: numbered{Smaller: true}})
		pretend.Histories = source
	}
	if c.Listed {
		names := []string{"a case", "another"}
		if c.Mistake {
			names[1] = "a_case"
		}
		pretend.Histories = Enumerated[numbered]{Cases: []numbered{{Edge: 0, Smaller: true}, {Edge: 1, Smaller: true}}}
		pretend.Label = func(n numbered) string { return names[n.Edge] }
		pretend.Calibrations = nil
	}
	second := &streamRunner{streamCase: c.streams(named), id: "other", places: places}

	col := &collection{t: t, config: config, ids: map[string]string{}}
	all := 0
	for _, p := range []Property[numbered, bool]{pretend, second.property()} {
		loaded, problem := p.collect(col, reflect.TypeOf(p))
		if problem != nil {
			run.problems = append(run.problems, problem.Error())
			continue
		}
		for _, u := range loaded.units {
			all++
			if u.run == nil {
				continue
			}
			run.runs = append(run.runs, p.ID+": "+u.raw)
			if p.ID == "pretend" || config.replay.Path != "" {
				run.units = append(run.units, u)
			}
			if p.ID == "other" && config.replay.Path != "" {
				run.stream = second
			}
		}
	}
	switch {
	case run.problems != nil:
		run.runs, run.units = nil, nil // Run runs nothing then, which testdata/register checks.
	case len(run.runs) == all:
		run.runs = []string{"all of them"}
	}
	return run, nil
}

// replay runs the one unit that does not stand aside.
func (run replayRun) replay(t *testing.T) (ran []place, failure, err error) {
	ran, failure = run.stream.runUnit(t, run.units[0].raw, run.units[0].run)
	if printed := run.stream.printedSeeds(); !slices.Equal(printed, []uint64{*run.seed}) {
		return nil, nil, fmt.Errorf("it printed the seeds %v", printed)
	}
	return ran, failure, nil
}

// typedSeeds are what somebody may type, and the seed that each means.
var typedSeeds = map[string]uint64{"7": 7, "0": 0, " 7 ": 7, "+7": 7, "-1": math.MaxUint64, "18446744073709551615": math.MaxUint64, "-9223372036854775808": 1 << 63}

var (
	fineSeeds      = []string{"7", "0", " 7 ", "+7", "-1", "18446744073709551615", "-9223372036854775808"}
	finePaths      = []string{"0", "1", "2", "2:0", "3", "5", "1:1", "0:0:0"}
	fineProperties = []string{"pretend", "pretend", "other"}
	fineUnits      = []string{"random seed: generated", "random seed: built 0"}

	// anyReplayCase is a run whose variables have mistakes, a replay, or a run of
	// everything.
	anyReplayCase = gen.OneOf(
		gen.Weight(2, replayCaseOf(
			typed(fineSeeds, "", " ", "x", "0x10", "1.5", "18446744073709551616", "-9223372036854775809"),
			typed(finePaths, "", " ", "x", "0:", " 0", "-1", "0x1", "0:99999999999999999999"),
			typed(fineProperties, "", " ", "nobody's", " pretend"),
			typed(fineUnits, "", "generated", "random seed: built 1", "fixed seed 1: generated", "random_seed:_generated", " random seed: generated"),
		)),
		replayCaseOf(gen.Ptr(gen.ConstantFrom(fineSeeds...)), gen.Ptr(gen.ConstantFrom(finePaths...)), gen.Ptr(gen.ConstantFrom(fineProperties...)), gen.Ptr(gen.ConstantFrom(fineUnits...))),
		replayCaseOf(gen.OneOf(unset, gen.Ptr(gen.ConstantFrom(fineSeeds...))), unset, unset, unset),
	)
	unset = gen.Constant[*string](nil)
)

func replayCaseOf(seed, path, property, unit gen.Arbitrary[*string]) gen.Arbitrary[replayCase] {
	return gen.Struct(
		gen.Field(func(c *replayCase) *string { return &c.Prefix }, gen.ConstantFrom("GORACLE", "QUOTA")),
		gen.Field(func(c *replayCase) *bool { return &c.Elsewhere }, mostly(gen.Constant(false), true)),
		gen.Field(func(c *replayCase) *bool { return &c.Retired }, mostly(gen.Constant(false), true)),
		gen.Field(func(c *replayCase) **string { return &c.Seed }, seed),
		gen.Field(func(c *replayCase) **string { return &c.Path }, path),
		gen.Field(func(c *replayCase) **string { return &c.Property }, property),
		gen.Field(func(c *replayCase) **string { return &c.Unit }, unit),
		gen.Field(func(c *replayCase) *bool { return &c.Listed }, gen.ConstantFrom(false, false, false, true)),
		gen.Field(func(c *replayCase) *bool { return &c.Mistake }, mostly(gen.Constant(false), true)),
		gen.Field(func(c *replayCase) *int { return &c.Breaks }, gen.OneOf(gen.Constant(0), gen.Weight(3, gen.Integer(1, 1_000)))),
		gen.Field(func(c *replayCase) *bool { return &c.SmallerBreaks }, gen.Bool()),
	)
}

// typed is most often a variable that is fine, and sometimes none or a bad one.
func typed(fine []string, bad ...string) gen.Arbitrary[*string] {
	return gen.OneOf(gen.Weight(6, gen.Ptr(gen.ConstantFrom(fine...))), unset, gen.Ptr(gen.ConstantFrom(bad...)))
}
