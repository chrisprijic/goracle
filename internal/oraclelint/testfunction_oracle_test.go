// This oracle owns the rules' shared answer to two questions: which values
// are a test's testing handle, and which functions go test runs, checked on
// the reports one lint of one rendered oracle file gives. It owns
// resolve.go#loader.testingParam, effects.go#loader.classify, and
// oraclelint.go#testEntry.
//
//	oraclelint.Lint(opts, ".") // → skip `x.Skip` for func h(x *testing.T) { x.Skip() }
//	oraclelint.Lint(opts, ".") // → nothing for func h(t *T) { t.Skip() } where T is the file's own type
//	oraclelint.Lint(opts, ".") // → rawFuzz only when the receiver's type is *testing.F
//	oraclelint.Lint(opts, ".") // → unitTest at Test_x and TestÜber, nothing at Testable or Testüber
//
// Why is a parameter named t of a local type T never a test? The rules ask
// where the parameter's type comes from, not what it is called: only the
// testing package's T, F, B, and TB, through whatever name the file
// imports it under, make a testing handle.
//
// Two parts make the answer. A testing handle is a parameter whose declared
// type, behind at most one pointer, is a member T, F, B, or TB of the
// imported testing package. A test entry is a top-level function whose name
// is Test, Fuzz, Benchmark, or Example followed by nothing or by a rune
// that is not a lowercase letter, other than TestMain.
//
// The laws: no-disabled (skip, alias, guarded), replayable-seed
// (sharedWrite), no-unit-test (a subtest), and oracle-property-only
// (rawFuzz, for F alone) report a use of a parameter exactly when it is a
// testing handle, whatever its name (agreement); and no-unit-test reads a function as a test entry exactly
// when go test's naming rule does (go help testfunc), so an entry that
// logs is unitTest and any other function is not read (recognition).
//
// The models read the drawn type, parameter name, call, and function name.
// The driver renders one function per line in an oracle file and keeps the
// reports of the four rules.
//
// Limits: a testing value held in a local variable, a type alias of
// testing.T, and a dot import of testing are not recognized by the rules
// and not generated (see the lint table). Methods are not test entries.
package oraclelint_test

import (
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type handleFile struct{ Sites []handleSite }

type handleSite struct{ Type, Name, Call int }

// handleTypes are parameter types; kind is the testing type each names, or
// "" for a value that is no testing handle.
var handleTypes = []struct{ text, kind string }{
	{"*testing.T", "T"}, {"testing.T", "T"}, {"*tst.T", "T"}, {"*testing.F", "F"},
	{"*testing.B", "B"}, {"testing.TB", "TB"},
	{"*T", ""}, {"*other.T", ""}, {"*other.F", ""}, {"int", ""},
}

var handleNames = []string{"t", "tb", "f", "x"}

// handleCalls are the uses each rule reads on a handle, with the reports
// a testing handle owes. rawFuzz is owed on an F alone.
var handleCalls = []struct {
	text string
	owes []owed
}{
	{"{v}.Skip()", []owed{{0, "no-disabled:skip", "{v}.Skip"}}},
	{"{v}.SkipNow()", []owed{{0, "no-disabled:skip", "{v}.SkipNow"}}},
	{`{v}.Setenv("ORACLE_SEED", "1")`, []owed{{0, "replayable-seed:sharedWrite", "{v}.Setenv"}}},
	{`{v}.Run("x", func(t *testing.T) {})`, []owed{{0, "no-unit-test:emptyTest", ""}}},
	{"{v}.Fuzz(fn)", []owed{{0, "oracle-property-only:rawFuzz", "{v}.Fuzz"}}},
	{"_ = {v}.Skip", []owed{{0, "no-disabled:alias", "{v}.Skip"}}},
	{"_ = {v}.Run", []owed{{0, "no-disabled:alias", "{v}.Run"}}},
	{`if ok { {v}.Run("x", func(t *testing.T) {}) }`, []owed{{0, "no-disabled:guarded", ""}, {0, "no-unit-test:emptyTest", ""}}},
}

const handleHeader = `package fixture_test

import (
	"testing"
	tst "testing"

	"example.com/other"
)

type T struct{}

func fn() {}

var ok bool

var _ = other.T{}
var _ tst.TB
`

var handleFirstSite = strings.Count(handleHeader, "\n") + 1

func (s handleSite) line(i int) string {
	v := handleNames[s.Name]
	call := strings.ReplaceAll(handleCalls[s.Call].text, "{v}", v)
	return "func site" + strconv.Itoa(i) + "(" + v + " " + handleTypes[s.Type].text + ") { " + call + " }"
}

func (h handleFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(handleHeader)
	for i, s := range h.Sites {
		b.WriteString(s.line(i) + "\n")
	}
	return map[string]string{"handles_oracle_test.go": b.String()}
}

// expectHandles: every rule reports a call on a testing handle and none on
// another value; rawFuzz owes a report on an F alone (docs/lint.md,
// no-disabled skip, replayable-seed sharedWrite, no-unit-test subtests,
// oracle-property-only rawFuzz).
func expectHandles(h handleFile) goracle.Trace[reports] {
	rs := reports{}
	for i, s := range h.Sites {
		kind := handleTypes[s.Type].kind
		for _, o := range handleCalls[s.Call].owes {
			if kind == "" || strings.HasSuffix(o.id, ":rawFuzz") && kind != "F" {
				continue
			}
			rs = append(rs, report{File: "handles_oracle_test.go", Line: handleFirstSite + i,
				ID: o.id, Arg: strings.ReplaceAll(o.arg, "{v}", handleNames[s.Name])})
		}
	}
	return observed(rs)
}

// The messages of the four rules that read a handle.
var handleIDs = map[string]bool{"skip": true, "sharedWrite": true, "emptyTest": true, "unitTest": true, "rawFuzz": true, "alias": true, "guarded": true}

func driveHandles(h handleFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, func(d oraclelint.Diagnostic) (report, bool) {
		return report{File: d.File, Line: d.Line, ID: strings.TrimPrefix(d.Rule, "oracle/") + ":" + d.ID, Arg: firstQuoted(d)}, handleIDs[d.ID]
	})
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateHandles(t *goracle.Tape) handleFile {
	h := handleFile{Sites: make([]handleSite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = handleSite{Type: t.Intn(len(handleTypes)), Name: t.Intn(len(handleNames)), Call: t.Intn(len(handleCalls))}
	}
	return h
}

func handleStates(h handleFile, _, _ goracle.Trace[reports]) []string {
	var s []string
	for _, site := range h.Sites {
		kind, name := handleTypes[site.Type].kind, handleNames[site.Name]
		switch {
		case kind != "" && name == "x":
			s = append(s, "handle with another name")
		case kind == "" && (name == "t" || name == "f"):
			s = append(s, "lookalike")
		}
		if site.Type == 2 {
			s = append(s, "renamed import")
		}
	}
	return s
}

func handleWith(site handleSite) func(handleFile) handleFile {
	return func(h handleFile) handleFile {
		h.Sites = append(h.Sites, site)
		return h
	}
}

var testFunctionAgreement = goracle.Property[handleFile, reports]{
	ID: "lint.test-function-agreement",
	Law: goracle.Law{Name: "agreement",
		Statement: "no-disabled (skip, alias, guarded), replayable-seed (sharedWrite), no-unit-test (subtests), and oracle-property-only (rawFuzz, on F alone) report a use of a parameter exactly when its declared type is the testing package's T, F, B, or TB under any import name, whatever the parameter is called.",
		Authority: "docs/lint.md, the four rules' entries; upstream tests/registration-only-oracle.property.test.js at ef99779, lint.test-function-agreement (the rules share one root recognizer).",
		Limits:    "Parameters only, one call per function. Local variables, aliases of testing types, and dot imports are not generated."},
	Owns:     []string{"resolve.go#loader.testingParam", "effects.go#loader.classify"},
	Generate: generateHandles,
	Runs:     100,
	Seeds:    []uint64{2026121314},
	States:   []string{"handle with another name", "lookalike", "renamed import"},
	Constructed: []goracle.Construction[handleFile]{
		{Name: "named x", Enters: []string{"handle with another name"}, Build: handleWith(handleSite{Type: 0, Name: 3, Call: 0})},
		{Name: "local T", Enters: []string{"lookalike"}, Build: handleWith(handleSite{Type: 6, Name: 0, Call: 0})},
		{Name: "renamed", Enters: []string{"renamed import"}, Build: handleWith(handleSite{Type: 2, Name: 1, Call: 2})},
	},
	Reached: handleStates,
	Model:   expectHandles,
	Driver:  driveHandles,
	Calibrations: []goracle.Calibration[handleFile, reports]{
		{Name: "one rule misses a handle that another sees", Case: "named x", Law: "agreement", Corrupt: dropFirst},
		{Name: "a rule reports a binding that is no testing handle", Case: "local T", Law: "agreement", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
			return observed(append(append(reports{}, tr[0].Value...), report{File: "handles_oracle_test.go", Line: handleFirstSite, ID: "no-disabled:skip", Arg: "t.Skip"}))
		}},
	},
}

// Recognition: each site is one function whose name a prefix and a suffix
// make. A method of a type is never an entry.
type entryFile struct{ Sites []entrySite }

type entrySite struct {
	Prefix, Suffix int
	Method         bool
}

var entryPrefixes = []struct{ name, params, body string }{
	{"Test", "t *testing.T", `t.Log("x")`},
	{"Fuzz", "f *testing.F", `f.Log("x")`},
	{"Benchmark", "b *testing.B", `b.Log("x")`},
	{"Example", "", "/* Output: x */"},
}

var entrySuffixes = []string{"X", "", "_x", "9", "Über", "x", "über", "able"}

// goTestRuns states go help testfunc: a name is the prefix followed by
// nothing or by a rune that is not a lowercase letter.
func goTestRuns(s entrySite) bool {
	if s.Method {
		return false
	}
	r, _ := utf8.DecodeRuneInString(entrySuffixes[s.Suffix])
	return entrySuffixes[s.Suffix] == "" || !unicode.IsLower(r)
}

func (s entrySite) line(i int) string {
	p := entryPrefixes[s.Prefix]
	name := p.name + entrySuffixes[s.Suffix]
	recv := ""
	if s.Method {
		recv = "(suite" + strconv.Itoa(i) + ") "
	}
	return "type suite" + strconv.Itoa(i) + " struct{}; func " + recv + name + "(" + p.params + ") { " + p.body + " }"
}

func (h entryFile) files() map[string]string {
	var b strings.Builder
	b.WriteString("package fixture_test\n\nimport \"testing\"\n\n")
	for i, s := range h.Sites {
		b.WriteString(s.line(i) + "\n")
	}
	return map[string]string{"entries_oracle_test.go": b.String()}
}

const entryFirstSite = 5

// expectEntries: a function go test runs that logs, or an example with an
// output comment, is unitTest at its name (docs/lint.md, no-unit-test).
// The rule reads syntax, so a repeated name is read twice.
func expectEntries(h entryFile) goracle.Trace[reports] {
	rs := reports{}
	for i, s := range h.Sites {
		if goTestRuns(s) {
			rs = append(rs, report{File: "entries_oracle_test.go", Line: entryFirstSite + i, ID: "unitTest"})
		}
	}
	return observed(rs)
}

func driveEntries(h entryFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, ofRule("no-unit-test", false))
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateEntries(t *goracle.Tape) entryFile {
	h := entryFile{Sites: make([]entrySite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = entrySite{Prefix: t.Intn(len(entryPrefixes)), Suffix: t.Intn(len(entrySuffixes)), Method: t.Intn(4) == 0}
	}
	return h
}

func entryStates(h entryFile, _, _ goracle.Trace[reports]) []string {
	var s []string
	for _, site := range h.Sites {
		switch {
		case site.Method:
			s = append(s, "method")
		case goTestRuns(site):
			s = append(s, "entry")
		default:
			s = append(s, "lowercase suffix")
		}
	}
	return s
}

func entryWith(site entrySite) func(entryFile) entryFile {
	return func(h entryFile) entryFile {
		h.Sites = append([]entrySite{site}, h.Sites...)
		return h
	}
}

var testSourceRecognition = goracle.Property[entryFile, reports]{
	ID: "lint.test-source-recognition",
	Law: goracle.Law{Name: "recognition",
		Statement: "no-unit-test reads a top-level function as a test entry exactly when go test runs it by name: Test, Fuzz, Benchmark, or Example followed by nothing or by a rune that is not a lowercase letter. A logging entry is unitTest at its name; other functions and methods are not read.",
		Authority: "go help testfunc; docs/lint.md, no-unit-test; upstream tests/test-source-recognition-oracle.property.test.js at ef99779, whose module-source tables have no Go counterpart.",
		Limits:    "Eight suffixes, four prefixes. Signatures are the ones go test expects; TestMain is the testMain rule's."},
	Owns:     []string{"oraclelint.go#testEntry", "rule_unittest.go#checkNoUnitTest"},
	Generate: generateEntries,
	Runs:     100,
	Seeds:    []uint64{2026121315},
	States:   []string{"entry", "lowercase suffix", "method"},
	Constructed: []goracle.Construction[entryFile]{
		{Name: "underscore", Enters: []string{"entry"}, Build: entryWith(entrySite{Prefix: 0, Suffix: 2})},
		{Name: "lowercase", Enters: []string{"lowercase suffix"}, Build: entryWith(entrySite{Prefix: 0, Suffix: 7})},
		{Name: "method", Enters: []string{"method"}, Build: entryWith(entrySite{Prefix: 1, Suffix: 0, Method: true})},
	},
	Reached: entryStates,
	Model:   expectEntries,
	Driver:  driveEntries,
	Calibrations: []goracle.Calibration[entryFile, reports]{
		{Name: "an entry not read", Case: "underscore", Law: "recognition", Corrupt: dropFirst},
		{Name: "a lowercase name read as an entry", Case: "lowercase", Law: "recognition", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
			return observed(append(append(reports{}, tr[0].Value...), report{File: "entries_oracle_test.go", Line: entryFirstSite, ID: "unitTest"}))
		}},
	},
}

func TestTestFunctionAgreement(t *testing.T) { testFunctionAgreement.Run(t) }
func TestTestSourceRecognition(t *testing.T) { testSourceRecognition.Run(t) }
