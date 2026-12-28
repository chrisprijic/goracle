package goracle

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unsafe"

	"github.com/chrisprijic/goracle/gen"
)

// needsPOSIX skips a test on Windows, where goracle prints lines for PowerShell
// and cmd. TestCustomRerunFailsAgain runs one there.
func needsPOSIX(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
}

// A rerunCase is a pretend property whose units all fail.
type rerunCase struct {
	Suites []string // the tests that it sits in, outermost first
	ID     string
	Kind   string // what its units are, a name in rerunKinds
	Names  []string
	File   string
	Prefix string // the Config's EnvPrefix
	// Multiplier is the runs multiplier of the run.
	Multiplier int
}

const (
	labelled    = "cases with labels"
	unnamed     = "cases without labels"
	unnamedMaps = "maps without labels"
	fixedOnes   = "fixed histories"
	atSeeds     = "constructed histories at seeds 1 and 11"
)

var rerunKinds = []string{labelled, unnamed, unnamedMaps, fixedOnes, atSeeds}

// A rerunReport is what each failing unit prints.
type rerunReport struct {
	// Lines are the Rerun lines, by unit. A unit without one has the zero line.
	Lines map[string]rerunLineReport
	// Moves is a unit whose name is another one when the property loads again,
	// and Paths one whose name holds a path of this machine.
	Moves, Paths string
}

// A rerunLineReport is what a shell gives to goracle when it runs the line.
type rerunLineReport struct {
	// Selects are the units that the pattern selects, and the whole names of the
	// tests that it selects in other suites and properties.
	Selects    []string
	File       string
	Multiplier string // the variable that the line sets, such as GORACLE=2
}

// property makes new histories each time.
func (c rerunCase) property() Property[any, Trace] {
	p := Property[any, Trace]{
		ID: c.ID, Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Model:  func(any, Trace) Trace { return nil },
		Driver: func(context.Context, any, Observe) error { return nil },
		Check:  func(any, Trace, Trace) *Violation { return &Violation{Checkpoint: "paid", Difference: "refused"} },
	}
	list, drawn := Enumerated[any]{}, Generated[any]{Arbitrary: gen.Constant[any](4), Runs: 1}
	for i, name := range c.Names {
		switch c.Kind {
		case labelled:
			list.Cases = append(list.Cases, i)
		case unnamed:
			list.Cases = append(list.Cases, &struct{ Err error }{fmt.Errorf("%w", errors.New(name))})
		case unnamedMaps:
			list.Cases = append(list.Cases, map[string]string{"c": name, "a": "tea", "b": ""})
		case fixedOnes:
			drawn.Fixed = append(drawn.Fixed, FixedHistory[any]{Name: name, History: 4})
		case atSeeds:
			drawn.Constructed = append(drawn.Constructed, ConstructedHistory[any]{Name: name, Build: func(base any) any { return base }})
			drawn.FixedSeeds, drawn.Bases = []uint64{1, 11}, 1
		}
	}
	p.Histories = drawn
	if len(list.Cases) > 0 {
		p.Histories = list
	}
	if c.Kind == labelled {
		p.Label = func(i any) string { return c.Names[i.(int)] }
	}
	return p
}

func (c rerunCase) units(t *testing.T) ([]unit, error) {
	config, err := Config{EnvPrefix: c.Prefix}.Parse(map[string]string{c.Prefix + "_RUNS_MULTIPLIER": fmt.Sprint(c.Multiplier)})
	if err != nil {
		return nil, err
	}
	p := c.property()
	compiled, err := p.compile()
	if err != nil {
		return nil, err
	}
	col := &collection{t: t, config: config, prefix: c.Prefix, file: c.File}
	if _, ok := p.Histories.(Enumerated[any]); ok {
		return compiled.enumeratedUnits(col)
	}
	return compiled.generatedUnits(col)
}

// A subtest calls f with a test of that name inside of another, as t.Run does.
type subtest = func(in *testing.T, name string, f func(*testing.T))

// rerunsOf runs each unit in a test of its own, below the one for its property.
func rerunsOf(t *testing.T, c rerunCase, run subtest) (report rerunReport, err error) {
	units, err := c.units(t)
	if err != nil {
		return report, err
	}
	again, err := c.units(t)
	if err != nil {
		return report, err
	}
	here, err := os.Getwd()
	if err != nil {
		return report, err
	}
	full := map[string]string{} // the whole name of each unit's test
	var failed, lines []string
	fail := func(property *testing.T) {
		for i, u := range units {
			if u.raw != again[i].raw {
				report.Moves = u.raw
			}
			if strings.Contains(u.raw, here) || strings.Contains(u.raw, "0x") {
				report.Paths = u.raw
			}
			run(property, subname(u.raw), func(test *testing.T) {
				full[u.raw] = test.Name()
				state := &unitState{t: test, out: new(strings.Builder), property: c.ID, name: u.raw}
				if failure := state.run(func(state *unitState) error { return u.run(test, state) }); failure != nil {
					failed = append(failed, u.raw)
					var line string
					line, err = rerunIn(failure.Error(), err)
					lines = append(lines, line)
				}
			})
		}
	}
	for _, name := range slices.Backward(append(slices.Clone(c.Suites), subname(c.ID))) {
		inside := fail
		fail = func(suite *testing.T) { run(suite, name, inside) }
	}
	fail(t)
	if err != nil {
		return report, err
	}
	words, err := shellWords(lines)
	if err != nil {
		return report, err
	}
	report.Lines = map[string]rerunLineReport{}
	for i, name := range failed {
		if lines[i] == "" {
			report.Lines[name] = rerunLineReport{}
			continue
		}
		w := words[i]
		if len(w) != 5 || w[1] != "replay" || w[2] != "-run" {
			return report, fmt.Errorf("%q runs goracle with %q", lines[i], w[1:])
		}
		line := rerunLineReport{Multiplier: w[0], File: w[4]}
		for _, u := range units {
			if selectsTest(w[3], full[u.raw]) {
				line.Selects = append(line.Selects, u.raw)
			}
		}
		for _, other := range besides(full[name]) {
			if selectsTest(w[3], other) {
				line.Selects = append(line.Selects, other)
			}
		}
		report.Lines[name] = line
	}
	return report, nil
}

// printedRerun is a Rerun line. A name may hold "Rerun: " too, so it also asks
// for the start of the command.
var printedRerun = regexp.MustCompile(`(?m)^Rerun: ((?:goracle |[A-Z]+_RUNS).*)$`)

// rerunIn is the command of the one Rerun line in text, or "". It keeps an
// earlier error.
func rerunIn(text string, earlier error) (string, error) {
	switch found := printedRerun.FindAllStringSubmatch(text, -1); {
	case len(found) > 1:
		return "", cmp.Or(earlier, fmt.Errorf("two Rerun lines in %s", text))
	case len(found) == 1:
		return found[0][1], earlier
	}
	return "", earlier
}

// besides are tests of the same name in suites and properties whose names hold
// those of the test.
func besides(test string) (others []string) {
	parts := strings.Split(test, "/")
	for i := range len(parts) - 1 {
		for _, longer := range []string{parts[i] + "s", "s" + parts[i]} {
			other := slices.Clone(parts)
			other[i] = longer
			others = append(others, strings.Join(other, "/"))
		}
	}
	return others
}

// shellWords are what a POSIX shell gives to goracle for each line: the runs
// multiplier that it sets, and then the arguments. An empty line has none.
func shellWords(lines []string) (words [][]string, err error) {
	script := `goracle() {
	printf '%s\0' "${GORACLE_RUNS_MULTIPLIER+GORACLE=$GORACLE_RUNS_MULTIPLIER}${QUOTA_RUNS_MULTIPLIER+QUOTA=$QUOTA_RUNS_MULTIPLIER}" "$@"
}
`
	for _, line := range lines {
		// Some shells keep a variable that is set for a function.
		script += "unset GORACLE_RUNS_MULTIPLIER QUOTA_RUNS_MULTIPLIER\n" + line + "\nprintf '\\001'\n"
	}
	sh := exec.Command("sh")
	sh.Stdin = strings.NewReader(script)
	out, err := sh.Output()
	if err != nil {
		return nil, fmt.Errorf("%w\n%s", err, script)
	}
	runs := bytes.Split(out, []byte{1})
	if len(runs) != len(lines)+1 {
		return nil, fmt.Errorf("the shell ran %d of %d lines\n%s", len(runs)-1, len(lines), script)
	}
	for _, run := range runs[:len(lines)] {
		words = append(words, strings.Split(strings.TrimSuffix(string(run), "\x00"), "\x00"))
	}
	return words, nil
}

// selectsTest says whether go test -run runs the test of that name. It matches
// each part of the name on its own, anywhere in it.
func selectsTest(pattern, name string) bool {
	patterns, parts := strings.Split(pattern, "/"), strings.Split(name, "/")
	for i, part := range parts {
		if i < len(patterns) && !regexp.MustCompile(patterns[i]).MatchString(part) {
			return false
		}
	}
	return true
}

// namedSubtest gives f a test that has the name that go test would give it, but
// that never ran. A real one would not run when -run selects one history of
// this oracle. TestRerunInPlainGo has real ones.
func namedSubtest(in *testing.T, name string, f func(*testing.T)) {
	test := new(testing.T)
	field := reflect.ValueOf(test).Elem().FieldByName("name")
	*(*string)(unsafe.Pointer(field.UnsafeAddr())) = in.Name() + "/" + written(name)
	f(test)
}

// written is a name as go test writes it.
func written(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsSpace(r):
			b.WriteByte('_')
		case !strconv.IsPrint(r):
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
