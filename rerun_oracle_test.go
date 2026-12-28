// When a case fails, goracle prints a command that runs that case again, and
// nothing else. Someone pastes it into a shell.
//
// Say a list has the cases "tea", "tea for 10" and "it's $HOME". The last fails.
//
//	Rerun: goracle replay -run '^TestTeas$/^teas$/^it'\''s_\$HOME$' teas_test.go
//
// The shell must not read $HOME, and the quote must not end the argument. When
// "tea" fails, its command must not run "tea for 10" too.
//
// A case without a label is named after its data. The name is the same on every
// machine, so a command from CI works at home.
//
// The driver gives such names to a pretend property whose units all fail, and
// hands each Rerun line to a real shell. Then it asks which of all the tests go
// test would run. The plain Go version is TestRerunInPlainGo.
//
// Limits: TestReplayGuard of cmd/goracle runs a few such lines through go test,
// and checks what goracle replay does with one. The Replay line of a random unit
// belongs to runner.replay.
package goracle

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func expectedRerun(c rerunCase) rerunReport {
	multiplier := ""
	if c.Multiplier > 1 {
		multiplier = fmt.Sprintf("%s=%d", c.Prefix, c.Multiplier)
	}
	report := rerunReport{Lines: map[string]rerunLineReport{}}
	fails := func(unit string) {
		report.Lines[unit] = rerunLineReport{Selects: []string{unit}, File: c.File, Multiplier: multiplier}
	}
	for _, name := range c.Names {
		switch c.Kind {
		case labelled:
			fails(name)
		case unnamed:
			fails(fmt.Sprintf(`{"$type":"*struct { Err error }","$value":{"Err":{"$type":"*fmt.wrapError","$value":{"msg":%[1]s,"err":{"$type":"*errors.errorString","$value":{"s":%[1]s}}}}}}`, quotedText(name)))
		case unnamedMaps:
			fails(fmt.Sprintf(`{"$type":"map[string]string","$value":{"a":"tea","b":"","c":%s}}`, quotedText(name)))
		case fixedOnes:
			fails("fixed history: " + name)
		}
	}
	if c.Kind != fixedOnes && c.Kind != atSeeds {
		return report
	}
	for _, campaign := range append(slices.Clone(c.Names), "generated") {
		if c.Kind == fixedOnes && campaign != "generated" {
			continue
		}
		report.Lines["random seed: "+campaign] = rerunLineReport{} // It has a Replay line.
		if c.Kind == atSeeds {
			fails("fixed seed 1: " + campaign)
			fails("fixed seed 11: " + campaign)
		}
	}
	return report
}

// quotedText is text as JSON.
func quotedText(text string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\a", `\u0007`, "&", `\u0026`).Replace(text) + `"`
}

// namePieces make up a name. Each means something to a shell, to a pattern or to
// go test, or makes one name the start of another.
var namePieces = []string{
	"tea", "tea", "Tea", "10", " ", " for ", "_", "/", "%", "%2F", "#01", "$HOME", "`true`", "'q'", `"q"`, `\`, "!", "‘", "’", "‚", "‛", "\t", "\n", "\a", "é", "[a-z]", "(", ")", "{2}", "|", "*", "+", "?", "^", "$", ".", ";", "&", ",", "=", "-", "~", "Rerun: ",
}

var anyName = gen.OneOf(
	gen.Weight(4, gen.MapBack(gen.Slice(gen.ConstantFrom(namePieces...), 1, 4), joined, func(name string) ([]string, bool) { return piecesOf(name, 4) })),
	gen.ConstantFrom(writtenNames...),
)

func joined(pieces []string) string { return strings.Join(pieces, "") }

// piecesOf takes a name apart into at most that many pieces.
func piecesOf(name string, most int) ([]string, bool) {
	if name == "" || most == 0 {
		return nil, name == ""
	}
	for _, piece := range namePieces {
		if rest, ok := strings.CutPrefix(name, piece); ok {
			if pieces, ok := piecesOf(rest, most-1); ok {
				return append([]string{piece}, pieces...), true
			}
		}
	}
	return nil, false
}

const shellText = "$HOME `true` 'q' \"q\" \\"

// writtenNames are those of the situations.
var writtenNames = []string{
	shellText, "a " + shellText, "tea", "Tea", "tea for 10", "for tea", "tea.", "teas", "t(e|a)*", "tea/10", "10", "a tea\n\a", "a tea", "refused", "refused twice", "", "generated 1",
}

var anyRerunCase = gen.Struct(
	gen.Field(func(c *rerunCase) *[]string { return &c.Suites }, gen.Slice(gen.ConstantFrom("a suite", "it's $HOME", "tea"), 0, 2)),
	gen.Field(func(c *rerunCase) *string { return &c.ID }, gen.OneOf(gen.Constant("teas"), gen.Filter(anyName, func(id string) bool { return strings.TrimSpace(id) != "" }))),
	gen.Field(func(c *rerunCase) *string { return &c.Kind }, gen.ConstantFrom(rerunKinds...)),
	gen.Field(func(c *rerunCase) *[]string { return &c.Names }, gen.UniqueSlice(anyName, final, 1, 4)),
	gen.Field(func(c *rerunCase) *string { return &c.File }, gen.ConstantFrom("teas_test.go", "shop/teas_test.go", "my shop/teas_test.go", "shop/(a&b)*_test.go", "my shop/it's_test.go", "./-shop/$HOME_test.go")),
	gen.Field(func(c *rerunCase) *int { return &c.Multiplier }, gen.ConstantFrom(1, 1, 2)),
	gen.Field(func(c *rerunCase) *string { return &c.Prefix }, gen.ConstantFrom("GORACLE", "QUOTA")),
)

// shellMeans are characters that mean something to a shell.
const shellMeans = "$`'\"\\!*?~;&| \n\t"

var rerunSituations = []situation[rerunCase]{
	rerunning("a label that a shell would read", labelled, anyWith(shellMeans), "a "+shellText, "tea"),
	rerunning("a label that starts another", labelled, oneStartsAnother, "tea", "tea for 10", "for tea"),
	rerunning("a label that a pattern would read", labelled, anyWith(`.*+?|()[]{}^$\`), "tea.", "teas", "t(e|a)*"),
	rerunning("labels in two cases", labelled, func(names []string) bool { return slices.Contains(names, "tea") && slices.Contains(names, "Tea") }, "tea", "Tea"),
	rerunning("a label with parts", labelled, anyWith("/"), "tea/10", "tea", "10"),
	rerunning("a label that go test writes otherwise", labelled, anyWith(" \n\t\a"), "a tea\n\a", "a tea"),
	rerunning("errors without labels", unnamed, oneStartsAnother, "refused", "refused twice", ""),
	rerunning("maps without labels", unnamedMaps, anyWith("te"), "tea"),
	rerunning("a fixed history that a shell would read", fixedOnes, anyWith(shellMeans), shellText, "tea"),
	rerunning("histories at two seeds", atSeeds, anyWith("te"), "generated 1", "tea"),
	{
		name:  "a property inside of two suites",
		holds: func(c rerunCase) bool { return len(c.Suites) == 2 },
		build: func(c rerunCase) rerunCase { c.Suites = []string{"it's $HOME", "tea"}; return c },
	},
	{
		name:  "a run with more histories",
		holds: func(c rerunCase) bool { return c.Multiplier == 2 },
		build: func(c rerunCase) rerunCase { c.Multiplier = 2; return c },
	},
	{
		name:  "a file that a shell would read",
		holds: func(c rerunCase) bool { return strings.ContainsAny(c.File, shellMeans) },
		build: func(c rerunCase) rerunCase { c.File = "my shop/it's_test.go"; return c },
	},
}

// rerunning is a property of that kind, whose names are like those.
func rerunning(name, kind string, like func(names []string) bool, names ...string) situation[rerunCase] {
	return situation[rerunCase]{
		name:  name,
		holds: func(c rerunCase) bool { return c.Kind == kind && like(c.Names) },
		build: func(c rerunCase) rerunCase { c.Kind, c.Names = kind, names; return c },
	}
}

func anyWith(chars string) func([]string) bool {
	return func(names []string) bool {
		return slices.ContainsFunc(names, func(name string) bool { return strings.ContainsAny(name, chars) })
	}
}

func oneStartsAnother(names []string) bool {
	return slices.ContainsFunc(names, func(short string) bool {
		return slices.ContainsFunc(names, func(long string) bool { return long != short && strings.HasPrefix(long, short) })
	})
}

func TestRerun(t *testing.T) {
	needsPOSIX(t)
	Run(t, Property[rerunCase, Trace]{
		ID: "runner.rerun",
		Law: Law{
			Statement: "A case, a fixed history and a fixed-seed unit that fail each print a Rerun line. " +
				"A shell that runs the line gives goracle replay one pattern, which selects exactly that test, and its file. " +
				"That holds when the name has characters that a shell, a pattern or go test reads, when it starts the name of another unit, and when the property sits inside other tests. " +
				"The line keeps the runs multiplier of its run, under the prefix of its Config. A random unit prints no such line. " +
				"A case without a label is named after its data, an error by its type and text. The name is the same each time the property loads, and holds no path of the machine.",
			Authority: "docs/reference.md#replay",
			Limits:    "Up to four names of up to four pieces, in up to two suites. An error that keeps a path in an exported field has it in its name. A POSIX shell, so Windows skips this. TestCustomRerunFailsAgain runs one in PowerShell.",
		},
		Owns: []string{"command.go#collection.rerunnable", "command.go#collection.rerun", "names.go#subname", "enumerated.go#property.enumeratedUnits", "generated.go#property.generatedUnits", "shrink.go#campaigns.report", "internal/evidence/command.go#NewCommand", "internal/evidence/command.go#Pattern"},
		Histories: Generated[rerunCase]{
			Arbitrary:   anyRerunCase,
			FixedSeeds:  []uint64{1},
			Runs:        100,
			States:      statesOf(rerunSituations),
			Constructed: constructedFrom(rerunSituations),
		},
		Reached: reachedIn(rerunSituations),
		Model:   func(c rerunCase, _ Trace) Trace { return Trace{{"rerun", expectedRerun(c)}} },
		Driver: func(_ context.Context, c rerunCase, observe Observe) error {
			report, err := rerunsOf(t, c, namedSubtest)
			if err == nil {
				observe("rerun", report)
			}
			return err
		},
		Check: Exact[rerunCase],
		Calibrations: []Calibration[rerunCase]{
			rerunsWrong("a line runs a longer name too", "a label that starts another", func(r *rerunReport) {
				r.Lines["tea"] = rerunLineReport{[]string{"tea", "tea for 10"}, r.Lines["tea"].File, r.Lines["tea"].Multiplier}
			}),
			rerunsWrong("a line runs the test of another suite", "a property inside of two suites", func(r *rerunReport) {
				for unit, line := range r.Lines {
					line.Selects = append(line.Selects, "TestPretend/teas/tea/"+unit)
					r.Lines[unit] = line
				}
			}),
			rerunsWrong("a line runs nothing", "a label that a shell would read", func(r *rerunReport) {
				r.Lines["tea"] = rerunLineReport{nil, r.Lines["tea"].File, r.Lines["tea"].Multiplier}
			}),
			rerunsWrong("a fixed seed prints no line", "histories at two seeds", func(r *rerunReport) { r.Lines["fixed seed 1: tea"] = rerunLineReport{} }),
			rerunsWrong("a line loses the multiplier", "a run with more histories", func(r *rerunReport) {
				for unit, line := range r.Lines {
					line.Multiplier = ""
					r.Lines[unit] = line
				}
			}),
			rerunsWrong("a name moves", "errors without labels", func(r *rerunReport) { r.Moves = "refused" }),
			rerunsWrong("a name holds a path", "errors without labels", func(r *rerunReport) { r.Paths = "refused" }),
		},
	})
}

// rerunsWrong is a runner that reports something else.
func rerunsWrong(name, history string, change func(*rerunReport)) Calibration[rerunCase] {
	return Calibration[rerunCase]{
		Name: name, History: Constructed(history), Law: "rerun",
		Fault: Corrupt(func(trace Trace, _ rerunCase) (Trace, bool) {
			report := trace[0].Value.(rerunReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}
