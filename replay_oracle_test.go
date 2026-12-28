// When a random history fails, goracle prints a command that runs that history
// again, and nothing else.
//
// Say the history at draw 2 of seed 7 broke the property "pretend". The shorter
// histories that goracle tried in its place all passed. It prints
//
//	Replay: GORACLE_SEED=7 GORACLE_PATH=2 GORACLE_PROPERTY='pretend' GORACLE_UNIT='random seed: generated' goracle replay ...
//
// The path is 2:0 when the first history to try in its place failed too.
//
// People also type these variables by hand. A path without a seed means
// nothing, so goracle says "GORACLE_PATH requires GORACLE_SEED" and runs
// nothing. When several are wrong, it names one of them, always in the same
// order.
//
// The driver loads two pretend properties under such variables. It runs what a
// path selects. Without a path, it runs each campaign unit, and then what the
// Replay line of each failure selects. The plain Go version is
// TestReplayInPlainGo.
//
// Limits: the end of the Replay line, a command that names a test and its file,
// belongs to TestChildFixtures, which runs it in a new process. So does the skip
// of the other tests.
package goracle

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// expectedProblem is the first problem of the variables, in the order that
// goracle looks for them.
func (c replayCase) expectedProblem() string {
	name := func(variable string) string { return c.Prefix + "_" + variable }
	requires := func(variable, other string) string { return name(variable) + " requires " + name(other) }
	blank := func(value *string) bool { return value == nil || strings.TrimSpace(*value) == "" }
	switch {
	case c.Retired:
		return fmt.Sprintf("Retired oracle replay variables are set: OLD_SEED. Use %s, %s, %s, and %s to select a replay, and %s to scale run counts.",
			name("SEED"), name("PATH"), name("PROPERTY"), name("UNIT"), name("RUNS_MULTIPLIER"))
	case c.Elsewhere:
		return "" // It reads none of them.
	case c.Seed == nil && c.Path != nil:
		return requires("PATH", "SEED")
	case c.Seed == nil && c.Property != nil:
		return requires("PROPERTY", "PATH")
	case c.Seed != nil && c.seed() == nil:
		return name("SEED") + " must be an integer"
	case c.Path == nil && c.Property != nil:
		return requires("PROPERTY", "PATH")
	case c.Path == nil && c.Unit != nil:
		return requires("UNIT", "PROPERTY")
	case c.Path == nil:
		return ""
	case blank(c.Path):
		return name("PATH") + " must be non-empty"
	case c.steps() == nil:
		return name("PATH") + " must contain colon-separated nonnegative integers"
	case blank(c.Property):
		return requires("PATH", "PROPERTY")
	case *c.Property != "pretend" && *c.Property != "other":
		return "unknown oracle property: " + *c.Property
	}
	return ""
}

// seed is the seed that the variable means, or nil.
func (c replayCase) seed() *uint64 {
	if c.Elsewhere || c.Seed == nil {
		return nil
	}
	if seed, ok := typedSeeds[*c.Seed]; ok {
		return &seed
	}
	return nil
}

// steps are the numbers of a path that is fine.
func (c replayCase) steps() []int {
	return map[string][]int{"0": {0}, "1": {1}, "2": {2}, "3": {3}, "5": {5}, "2:0": {2, 0}, "1:1": {1, 1}, "0:0:0": {0, 0, 0}}[*c.Path]
}

func expectedReplay(c replayCase) (report replayReport) {
	if report.Problem = c.expectedProblem(); report.Problem != "" {
		return report
	}
	replays := !c.Elsewhere && c.Path != nil
	random := []string{"random seed: built 0", "random seed: generated"}
	quoted := `"random seed: built 0", "random seed: generated"`

	for _, id := range []string{"pretend", "other"} {
		listed, selected := id == "pretend" && c.Listed, replays && *c.Property == id
		problem := ""
		switch {
		case id == "pretend" && c.Mistake && listed:
			problem = `pretend: units "a case" and "a_case" both run as the subtest a_case. Rename one of them`
		case id == "pretend" && c.Mistake:
			problem = `pretend: units "fixed history: a fixed one" and "fixed history: a_fixed_one" both run as the subtest fixed_history:_a_fixed_one. Rename one of them`
		case !selected || listed && c.Unit == nil:
		case listed:
			problem = fmt.Sprintf("%s: %s_UNIT names %q, but an enumerated source has no random units to replay", id, c.Prefix, *c.Unit)
		case c.Unit == nil:
			problem = fmt.Sprintf("%s: %[2]s_PATH of a generated source requires %[2]s_UNIT, the random unit whose path it replays: one of %[3]s. A failing unit's Replay line prints it", id, c.Prefix, quoted)
		case !slices.Contains(random, *c.Unit):
			problem = fmt.Sprintf("%s: %s_UNIT names %q, which is no random unit of this property; its random units are %s", id, c.Prefix, *c.Unit, quoted)
		default:
			report.Runs = []string{id + ": " + *c.Unit}
			report.Replayed, report.Fails = c.replayed()
		}
		if problem != "" {
			report.Problems = append(report.Problems, problem)
		}
	}
	if len(report.Problems) > 0 {
		return replayReport{Problems: report.Problems}
	}
	if !replays {
		report.Runs = []string{"all of them"}
		if !c.Listed {
			report.Lines = c.expectedLines()
		}
	}
	return report
}

// replayed is the one history that a path selects, and whether it fails.
func (c replayCase) replayed() (ran []place, fails bool) {
	streams, steps := c.streams(c.seed()), c.steps()
	if *c.Unit != "random seed: generated" && steps[0] >= streams.Bases+streams.DrawnBases {
		return nil, true // It builds no such base.
	}
	from := place{Seed: streams.seedAt(*streams.Seed, true, 0), Draw: steps[0], Built: strings.TrimPrefix(*c.Unit, "random seed: ")}
	if from.Built == "generated" {
		from.Built = ""
	}
	if len(steps) > 1 {
		// A drawn history has one smaller one, which has none.
		if !slices.Equal(steps[1:], []int{0}) {
			return nil, true
		}
		from.Smaller = true
	}
	return []place{from}, streams.breaks(from)
}

// expectedLines are the Replay lines of a run without a path.
func (c replayCase) expectedLines() map[string]replayLineReport {
	lines := map[string]replayLineReport{}
	streams := c.streams(c.seed())
	for name, unit := range expectedStreams(streams).Runs[0].Units {
		if unit.Again == nil {
			continue
		}
		failed := unit.Again[0]
		_, random, _ := strings.Cut(unit.Replay, " of ")
		line := replayLineReport{Selects: unit.Replay, Runs: []string{"pretend: " + random}, Replayed: unit.Again, Fails: true, Same: true}
		if name == atSeedOne && failed.Draw >= streams.Bases {
			line.Base = fmt.Sprintf("base %[1]d, %[1]d of built 0 at %[2]s, not 1", failed.Draw, failed.Seed)
		}
		lines[name] = line
	}
	return lines
}

var replaySituations = []situation[replayCase]{
	misread("a variable of an older version comes before anything else", "Retired", func(c *replayCase) {
		c.Retired, c.Elsewhere, c.Seed, c.Path = true, false, new("x"), new("x")
	}),
	misread("a path has no seed", "PATH requires NAME_SEED", func(c *replayCase) { c.typing(nil, new("x"), nil, new("")) }),
	misread("a property has no seed and no path", "PROPERTY requires NAME_PATH", func(c *replayCase) { c.typing(nil, nil, new("nobody's"), new("")) }),
	misread("the seed is no integer, and the path is wrong too", "SEED must be", func(c *replayCase) { c.typing(new("x"), new("x"), nil, new("")) }),
	misread("the path is empty", "PATH must be non-empty", func(c *replayCase) { c.typing(new("7"), new(" "), nil, new("")) }),
	misread("the path is empty, and nobody registered the property", "PATH must be non-empty", func(c *replayCase) { c.typing(new("7"), new(""), new("nobody's"), new("")) }),
	misread("the path has something else than numbers", "PATH must contain", func(c *replayCase) { c.typing(new("7"), new("x"), nil, new("")) }),
	misread("the path has something else than numbers, and nobody registered the property", "PATH must contain", func(c *replayCase) { c.typing(new("7"), new("x"), new("nobody's"), new("")) }),
	misread("a path has no property", "PATH requires NAME_PROPERTY", func(c *replayCase) { c.typing(new("7"), new("0"), nil, new("")) }),
	misread("nobody registered the property", "unknown oracle property", func(c *replayCase) { c.typing(new("7"), new("0"), new("nobody's"), new("")) }),
	misread("a unit has no property", "UNIT requires NAME_PROPERTY", func(c *replayCase) { c.typing(new("7"), nil, nil, new("")) }),
	{"the variables have another prefix", func(c replayCase) bool { return !c.Retired && c.Elsewhere && c.Seed == nil && c.Path != nil }, func(c replayCase) replayCase {
		c.typing(nil, new("x"), nil, nil)
		c.Elsewhere = true
		return c
	}},
	loaded("a path of a generated property has no unit", "requires", func(c *replayCase) { c.typing(new("7"), new("0"), new("pretend"), nil) }),
	typedAs("only a unit, and it is empty", nil, nil, nil, new("")),
	typedAs("only a path, and it is empty", nil, new(""), nil, nil),
	typedAs("only a property, and it is empty", nil, nil, new(""), nil),
	typedAs("an empty property without a path", new("7"), nil, new(""), nil),
	typedAs("the seed is below the smallest one", new("-9223372036854775809"), nil, nil, nil),
	typedAs("the seed is no integer, and a unit has no property", new("x"), nil, nil, new("generated")),
	typedAs("the path is a hexadecimal number", new("7"), new("0x1"), new("pretend"), new("random seed: generated")),
	typedAs("the property has a space before it", new("7"), new("0"), new(" pretend"), new("random seed: generated")),
	typedAs("the unit has a space before it", new("7"), new("0"), new("pretend"), new(" random seed: generated")),
	typedAs("the unit is spelled as go test prints it", new("7"), new("0"), new("pretend"), new("random_seed:_generated")),
	loaded("the unit is not a random one", "no random unit", func(c *replayCase) {
		c.typing(new("7"), new("0"), new("pretend"), new("fixed seed 1: generated"))
	}),
	loaded("a property that lists its cases has no random unit", "an enumerated source", func(c *replayCase) {
		c.typing(new("7"), new("0"), new("pretend"), new(""))
		c.Listed = true
	}),
	loaded("another mistake of the property comes before its unit", "Rename one", func(c *replayCase) {
		c.typing(new("7"), new("0"), new("pretend"), new(""))
		c.Mistake = true
	}),
	{"a path selects one history of another property", func(c replayCase) bool {
		return strings.HasPrefix(strings.Join(expectedReplay(c).Runs, ""), "other: ")
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("0"), new("other"), new("random seed: generated"))
		return c
	}},
	{"the history that a path selects still fails", func(c replayCase) bool {
		report := expectedReplay(c)
		return report.Fails && len(report.Replayed) == 1 && !report.Replayed[0].Smaller
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("2"), new("pretend"), new("random seed: built 0"))
		return c.breaking(func(c replayCase) bool { return expectedReplay(c).Fails })
	}},
	{"a path goes on to a smaller history", func(c replayCase) bool {
		ran := expectedReplay(c).Replayed
		return len(ran) == 1 && ran[0].Smaller
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("2:0"), new("pretend"), new("random seed: generated"))
		return c
	}},
	{"a smaller history that a path selects fails too", func(c replayCase) bool {
		report := expectedReplay(c)
		return report.Fails && len(report.Replayed) == 1 && report.Replayed[0].Smaller
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("2:0"), new("pretend"), new("random seed: built 0"))
		c.SmallerBreaks = true
		return c.breaking(func(c replayCase) bool { return expectedReplay(c).Fails })
	}},
	{"a path selects nothing", func(c replayCase) bool {
		report := expectedReplay(c)
		return report.Fails && report.Replayed == nil
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("1:1"), new("pretend"), new("random seed: generated"))
		return c
	}},
	{"nothing replays, since the path is of a property that lists its cases", func(c replayCase) bool {
		report := expectedReplay(c)
		return report.Problem == "" && report.Problems == nil && report.Runs == nil
	}, func(c replayCase) replayCase {
		c.typing(new("7"), new("0"), new("pretend"), nil)
		c.Listed = true
		return c
	}},
	{"a drawn base fails at a fixed seed", func(c replayCase) bool { return c.Seed != nil && c.drawnBaseLine() }, func(c replayCase) replayCase {
		c.typing(new("7"), nil, nil, nil)
		return c.breaking(replayCase.drawnBaseLine)
	}},
	{"a drawn base fails in a run without a seed", func(c replayCase) bool { return c.Seed == nil && c.drawnBaseLine() }, func(c replayCase) replayCase {
		c.typing(nil, nil, nil, nil)
		return c.breaking(replayCase.drawnBaseLine)
	}},
	{"every campaign unit prints the Replay line of a smaller history", func(c replayCase) bool { return len(expectedReplay(c).Lines) == 4 && c.SmallerBreaks }, func(c replayCase) replayCase {
		c.typing(new("0"), nil, nil, nil)
		c.SmallerBreaks = true
		return c.breaking(func(c replayCase) bool { return len(expectedReplay(c).Lines) == 4 })
	}},
}

// typing sets the four variables, of two properties without a mistake.
func (c *replayCase) typing(seed, path, property, unit *string) {
	c.Retired, c.Elsewhere, c.Listed, c.Mistake = false, false, false, false
	c.Seed, c.Path, c.Property, c.Unit = seed, path, property, unit
}

// breaking chooses histories that break the law, until it holds.
func (c replayCase) breaking(holds func(replayCase) bool) replayCase {
	for c.Breaks = 1; !holds(c); c.Breaks++ {
	}
	return c
}

const atSeedOne = "fixed seed 1: built 0"

func (c replayCase) drawnBaseLine() bool { return expectedReplay(c).Lines[atSeedOne].Base != "" }

// misread is a run whose variables have that problem first, with a property or
// without one as in the example that change makes.
func misread(name, problem string, change func(*replayCase)) situation[replayCase] {
	return situation[replayCase]{name, func(c replayCase) bool {
		built := c
		change(&built)
		return (c.Property == nil) == (built.Property == nil) && strings.Contains(expectedReplay(c).Problem, strings.ReplaceAll(problem, "NAME", c.Prefix))
	}, func(c replayCase) replayCase { change(&c); return c }}
}

// typedAs is a run with exactly these variables, and no other mistake.
func typedAs(name string, seed, path, property, unit *string) situation[replayCase] {
	build := func(c replayCase) replayCase { c.typing(seed, path, property, unit); return c }
	return situation[replayCase]{name, func(c replayCase) bool { return reflect.DeepEqual(c, build(c)) }, build}
}

// loaded is a run in which only one property fails to load, with that problem.
func loaded(name, problem string, change func(*replayCase)) situation[replayCase] {
	return situation[replayCase]{name, func(c replayCase) bool {
		problems := expectedReplay(c).Problems
		return len(problems) == 1 && strings.Contains(problems[0], problem)
	}, func(c replayCase) replayCase { change(&c); return c }}
}

func TestReplay(t *testing.T) {
	Run(t, Property[replayCase, Trace]{
		ID: "runner.replay",
		Law: Law{
			Statement: "A failing campaign unit prints a Replay line: the seed, path and property of its counterexample, and the random unit of the same name, under the configured prefix. " +
				"When a fixed seed fails at a drawn base, the seed is the one of the run. The failure then names the base, and tells the reader to replay it on the base commit, and to file a failure that both share and not to block on it. " +
				"Under the line's variables only that random unit runs. It runs the counterexample alone, and fails with it. " +
				"The variables are read in this order, and the first problem is the one reported: a variable of an older version, a path without a seed, a property without a path, a seed that is no integer, an empty path, one that is not numbers, a path without a property, a property that is not registered. A unit without a property comes last. " +
				"Then a property that a path selects fails to load when it is generated and no unit is named, and when the named unit is not one of its random units, also when it lists its cases. " +
				"Every other mistake of the property comes first.",
			Authority: "docs/reference.md#replay",
			Limits:    "Two properties, one with a mistake at most, three draws and one constructed history. Integers and paths as somebody types them, from a fixed list.",
		},
		Owns: []string{
			"config.go#Config.read", "config.go#parseSeed", "config.go#parsePath", "config.go#RunConfig.CheckRegistered",
			"register.go#property.selectReplay", "campaign.go#campaigns.replay", "shrink.go#campaigns.replayLine", "shrink.go#replayOf",
		},
		Histories: Generated[replayCase]{
			Arbitrary:   anyReplayCase,
			FixedSeeds:  []uint64{1},
			Runs:        200,
			States:      statesOf(replaySituations),
			Constructed: constructedFrom(replaySituations),
		},
		Reached: reachedIn(replaySituations),
		Model:   func(c replayCase, _ Trace) Trace { return Trace{{"replay", expectedReplay(c)}} },
		Driver: func(_ context.Context, c replayCase, observe Observe) error {
			report, err := replayOfRun(t, c)
			if err == nil {
				observe("replay", report)
			}
			return err
		},
		Check: Exact[replayCase],
		Calibrations: []Calibration[replayCase]{
			replaysWrong("an older version's variable is ignored", "a variable of an older version comes before anything else", func(r *replayReport) { r.Problem = "GORACLE_SEED must be an integer" }),
			replaysWrong("a path without a seed draws one", "a path has no seed", func(r *replayReport) { *r = replayReport{Runs: []string{"all of them"}} }),
			replaysWrong("the prefix is always GORACLE", "the variables have another prefix", func(r *replayReport) { *r = replayReport{Problem: "GORACLE_PATH requires GORACLE_SEED"} }),
			replaysWrong("a wrong unit runs nothing", "the unit is not a random one", func(r *replayReport) { r.Problems = nil }),
			replaysWrong("the unit comes before another mistake", "another mistake of the property comes before its unit", func(r *replayReport) {
				r.Problems = []string{`pretend: GORACLE_UNIT names "", which is no random unit`}
			}),
			replaysWrong("the other property runs too", "a path selects one history of another property", func(r *replayReport) {
				r.Runs = append(r.Runs, "pretend: random seed: generated")
			}),
			replaysWrong("a path runs every history before it", "the history that a path selects still fails", func(r *replayReport) {
				first := r.Replayed[0]
				first.Draw = 0
				r.Replayed = append([]place{first}, r.Replayed...)
			}),
			replaysWrong("a drawn base replays at the fixed seed", "a drawn base fails at a fixed seed", inLine(func(l *replayLineReport) {
				l.Selects = selects(1, 2, "random seed: built 0")
			})),
			replaysWrong("the failure does not name the drawn base", "a drawn base fails in a run without a seed", inLine(func(l *replayLineReport) { l.Base = "" })),
			replaysWrong("a line starts before the smaller history", "every campaign unit prints the Replay line of a smaller history", inLine(func(l *replayLineReport) {
				l.Selects = strings.Replace(l.Selects, ":0 of", " of", 1)
			})),
			replaysWrong("a line replays another failure", "every campaign unit prints the Replay line of a smaller history", inLine(func(l *replayLineReport) { l.Same = false })),
		},
	})
}

func inLine(change func(*replayLineReport)) func(*replayReport) {
	return func(r *replayReport) {
		line := r.Lines[atSeedOne]
		change(&line)
		r.Lines[atSeedOne] = line
	}
}

// replaysWrong is a runner that reports something else.
func replaysWrong(name, history string, change func(*replayReport)) Calibration[replayCase] {
	return Calibration[replayCase]{
		Name: name, History: Constructed(history), Law: "replay",
		Fault: Corrupt(func(trace Trace, _ replayCase) (Trace, bool) {
			report := trace[0].Value.(replayReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}
