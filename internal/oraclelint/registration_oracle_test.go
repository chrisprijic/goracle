// This oracle owns oracle/no-unit-test's promise that an oracle file
// registers its tests only through complete goracle.Property values,
// checked on the reports one lint of one rendered package gives. It owns
// rule_unittest.go.
//
//	oraclelint.Lint(opts, ".") // → nothing for func TestX(t *testing.T) { p.Run(t) }
//	oraclelint.Lint(opts, ".") // → unitTest at a test that asserts on its own
//	oraclelint.Lint(opts, ".") // → emptyTest at a test whose only statement is t.Skip
//	oraclelint.Lint(opts, ".") // → importedRegistration `checkCases` at a call of a helper that writes its own subtests
//	oraclelint.Lint(opts, ".") // → incompleteProperty at made().Run(t): no literal shows the plan
//
// Why report checkCases(t) at its call? The helper writes the body of
// a subtest. Its assertions would otherwise run as part of an oracle.
//
// Three parts make the rule. A test entry is a function go test runs:
// Test, Fuzz, Benchmark, or Example with an output comment, by the naming
// rule. A clean statement registers a property, declares one, sets the test
// up, skips, runs a clean subtest, or calls a clean helper, or is control
// flow around such statements. A helper's shape says whose subtest body it
// registers: none, its caller's, or its own.
//
// The law (docs/lint.md, no-unit-test): in every oracle file, a Test or Fuzz
// entry that does anything else is unitTest, one that registers nothing is
// emptyTest, a subtest is judged where it is written, a helper in another
// file or package that registers its own subtests is importedRegistration
// at the call, a helper given a body is unitTest at the call, a Benchmark
// and an Example with output are unitTest, and a registration whose literal
// lacks Resolve or a Driver with a model is incompleteProperty. A file that
// is no oracle file is not read.
//
// The model reads the list of test templates and the file's role. Each
// template carries the reports it owes, by line offset. The driver renders
// them with fixed helper files and keeps the rule's reports.
//
// Limits: helpers reached through methods and properties held in maps or
// ranges are not generated; the rule does not follow them.
package oraclelint_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type regFile struct {
	Role  int
	Tests []int
}

type owed struct {
	offset  int
	id, arg string
}

// regTemplates are test entries, {N} made unique per position, with the
// reports each owes and whether it writes a Property literal itself.
var regTemplates = []struct {
	lines   []string
	owes    []owed
	literal bool
}{
	{lines: []string{"func TestRegisters{N}(t *testing.T) { p.Run(t) }"}},
	{lines: []string{"func FuzzRegisters{N}(f *testing.F) { p.Fuzz(f) }"}},
	{lines: []string{"func TestDeclared{N}(t *testing.T) {", "\tt.Parallel()",
		`	q := goracle.Property[int, int]{ID: "q", Model: model, Driver: drive}`, "\tq.Run(t)", "}"}, literal: true},
	{lines: []string{`func TestResolved{N}(t *testing.T) { goracle.Property[int, int]{ID: "s", Resolve: resolve}.Run(t) }`}, literal: true},
	{lines: []string{"func TestLoop{N}(t *testing.T) {", "\tfor range 2 {", "\t\tp.Run(t)", "\t}", "}"}},
	{lines: []string{`func TestSub{N}(t *testing.T) { t.Run("p", func(t *testing.T) { p.Run(t) }) }`}},
	{lines: []string{"func TestHelper{N}(t *testing.T) { register(t) }"}},
	{lines: []string{"func TestLocal{N}(t *testing.T) { q := p; q.Run(t) }"}},
	{lines: []string{"func ExampleQuiet{N}() {}"}},
	{lines: []string{"func Testable{N}(t *testing.T) { t.Log(\"x\") }"}},
	{lines: []string{"func TestUnit{N}(t *testing.T) {", `	if p.ID != "p" {`, `		t.Error("id")`, "\t}", "}"}, owes: []owed{{0, "unitTest", ""}}},
	{lines: []string{"func TestEmpty{N}(t *testing.T) {}"}, owes: []owed{{0, "emptyTest", ""}}},
	{lines: []string{"func TestParallel{N}(t *testing.T) { t.Parallel() }"}, owes: []owed{{0, "emptyTest", ""}}},
	{lines: []string{`func TestSkip{N}(t *testing.T) { t.Skip("later") }`}, owes: []owed{{0, "emptyTest", ""}}},
	{lines: []string{"func TestSubUnit{N}(t *testing.T) {", `	t.Run("u", func(t *testing.T) { t.Log("x") })`, "}"}, owes: []owed{{1, "unitTest", ""}}},
	{lines: []string{"func TestSubEmpty{N}(t *testing.T) {", `	t.Run("e", func(t *testing.T) {})`, "}"}, owes: []owed{{1, "emptyTest", ""}}},
	{lines: []string{"func TestCheck{N}(t *testing.T) { check(t) }"}, owes: []owed{{0, "unitTest", ""}}},
	{lines: []string{"func TestOwn{N}(t *testing.T) {", "\tcheckCases(t)", "}"}, owes: []owed{{1, "importedRegistration", "checkCases"}}},
	{lines: []string{"func TestModule{N}(t *testing.T) {", "\toracletest.RegisterOwn(t)", "}"}, owes: []owed{{1, "importedRegistration", "RegisterOwn"}}},
	{lines: []string{"func TestBody{N}(t *testing.T) {", "\teach(t, func(t *testing.T) { p.Run(t) })", "}"}, owes: []owed{{1, "unitTest", ""}}},
	{lines: []string{"func TestPartial{N}(t *testing.T) {", "\tpartial.Run(t)", "}"}, owes: []owed{{1, "incompleteProperty", ""}}},
	{lines: []string{"func TestMade{N}(t *testing.T) {", "\tmade().Run(t)", "}"}, owes: []owed{{1, "incompleteProperty", ""}}},
	{lines: []string{"func BenchmarkDo{N}(b *testing.B) {}"}, owes: []owed{{0, "unitTest", ""}}},
	{lines: []string{"func ExampleDo{N}() {", "\t// Output: 1", "}"}, owes: []owed{{0, "unitTest", ""}}},
	{lines: []string{"func FuzzRaw{N}(f *testing.F) { f.Fuzz(func(t *testing.T, n int) {}) }"}, owes: []owed{{0, "unitTest", ""}}},
}

var regRoles = []string{"quota_oracle_test.go", "oracle_test.go", "quota_test.go"}

const regHeader = `package fixture_test

import (
	"testing"

	"fixture/oracletest"
	"github.com/chrisprijic/goracle"
)

func register(t *testing.T) { p.Run(t) }

func check(t *testing.T) {
	if p.ID != "p" {
		t.Error("id")
	}
}
`

// regSupport are the files beside the oracle file: the properties, the
// helpers in another file, and a module package with its own subtests.
var regSupport = map[string]string{
	"quota.go": "package fixture\n\nfunc Do() int { return 1 }\n",
	"props_test.go": `package fixture_test

import "github.com/chrisprijic/goracle"

func model(int) goracle.Trace[int] { return nil }

func drive(int, *goracle.Recorder[int]) error { return nil }

func resolve(int) goracle.Plan[int] { return goracle.Plan[int]{} }

var p = goracle.Property[int, int]{ID: "p", Model: model, Driver: drive}

var partial = goracle.Property[int, int]{ID: "partial", Driver: drive}

func made() goracle.Property[int, int] { return p }
`,
	"helpers_test.go": `package fixture_test

import "testing"

func checkCases(t *testing.T) {
	t.Run("own", func(t *testing.T) {
		if p.ID != "p" {
			t.Error("id")
		}
	})
}

func each(t *testing.T, body func(*testing.T)) { t.Run("a", body) }
`,
	"oracletest/oracletest.go": `package oracletest

import "testing"

func RegisterOwn(t *testing.T) {
	t.Run("own", func(t *testing.T) {
		if 1+1 != 2 {
			t.Error("arithmetic")
		}
	})
}
`,
}

func (h regFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(regHeader)
	for i, t := range h.Tests {
		b.WriteString("\n" + strings.ReplaceAll(strings.Join(regTemplates[t].lines, "\n"), "{N}", strconv.Itoa(i)) + "\n")
	}
	files := maps(regSupport, regRoles[h.Role], b.String())
	return files
}

// oracle: a file named oracle_test.go or *_oracle_test.go is an oracle
// file, and so is any file that writes a Property literal (docs/lint.md,
// file roles).
func (h regFile) oracle() bool {
	return h.Role < 2 || slices.ContainsFunc(h.Tests, func(t int) bool { return regTemplates[t].literal })
}

func expectRegistrations(h regFile) goracle.Trace[reports] {
	rs := reports{}
	if !h.oracle() {
		return observed(rs)
	}
	line := strings.Count(regHeader, "\n") + 2
	for _, t := range h.Tests {
		for _, o := range regTemplates[t].owes {
			rs = append(rs, report{File: regRoles[h.Role], Line: line + o.offset, ID: o.id, Arg: o.arg})
		}
		line += len(regTemplates[t].lines) + 1
	}
	return observed(rs)
}

func driveRegistrations(h regFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, func(d oraclelint.Diagnostic) (report, bool) {
		rep, ok := ofRule("no-unit-test", true)(d)
		return rep, ok && rep.File == regRoles[h.Role]
	})
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

func generateRegistrations(t *goracle.Tape) regFile {
	h := regFile{Role: t.Intn(len(regRoles)), Tests: make([]int, 1+t.Intn(6))}
	for i := range h.Tests {
		h.Tests[i] = t.Intn(len(regTemplates))
	}
	return h
}

func registrationStates(h regFile, _, want goracle.Trace[reports]) []string {
	var s []string
	for _, r := range want[0].Value {
		s = append(s, r.ID)
	}
	if !h.oracle() {
		s = append(s, "not an oracle file")
	} else if len(want[0].Value) == 0 {
		s = append(s, "clean registrations")
	}
	return s
}

func regWith(role int, tests ...int) func(regFile) regFile {
	return func(h regFile) regFile {
		h.Role = role
		h.Tests = append(h.Tests, tests...)
		return h
	}
}

var registrationOnly = goracle.Property[regFile, reports]{
	ID: "lint.registration-only",
	Law: goracle.Law{Name: "registration only",
		Statement: "In every oracle file, each Test or Fuzz entry that does anything but register complete properties is unitTest, one that registers nothing is emptyTest, a subtest is judged where it is written, a helper elsewhere that writes its own subtests is importedRegistration at the call, a helper given a body is unitTest at the call, Benchmark and Example with output are unitTest, and a registration whose literal lacks a complete plan is incompleteProperty. Files that are not oracle files are not read.",
		Authority: "docs/lint.md, no-unit-test and file roles; goracle-design step 1 (an oracle file holds only properties); upstream tests/registration-only-oracle.property.test.js at ef99779.",
		Limits:    "Up to six test entries per file, with fixed helper files and one module package."},
	Owns:     []string{"rule_unittest.go"},
	Generate: generateRegistrations,
	Runs:     100,
	Seeds:    []uint64{2026121313},
	States:   []string{"unitTest", "emptyTest", "importedRegistration", "incompleteProperty", "clean registrations", "not an oracle file"},
	Constructed: []goracle.Construction[regFile]{
		{Name: "unit", Enters: []string{"unitTest"}, Build: func(h regFile) regFile { return regWith(h.Role%2, 10)(h) }},
		{Name: "empty", Enters: []string{"emptyTest"}, Build: func(h regFile) regFile { return regWith(h.Role%2, 13)(h) }},
		{Name: "imported", Enters: []string{"importedRegistration"}, Build: func(h regFile) regFile { return regWith(h.Role%2, 17, 18)(h) }},
		{Name: "incomplete", Enters: []string{"incompleteProperty"}, Build: func(h regFile) regFile { return regWith(h.Role%2, 21)(h) }},
		{Name: "clean", Enters: []string{"clean registrations"}, Build: func(h regFile) regFile {
			h.Role, h.Tests = 0, []int{h.Tests[0] % 10, 2}
			return h
		}},
		{Name: "plain", Enters: []string{"not an oracle file"}, Build: func(h regFile) regFile {
			h.Role, h.Tests = 2, append(slices.DeleteFunc(slices.Clone(h.Tests), func(t int) bool { return regTemplates[t].literal }), 10)
			return h
		}},
	},
	Reached: registrationStates,
	Model:   expectRegistrations,
	Driver:  driveRegistrations,
	Calibrations: []goracle.Calibration[regFile, reports]{
		{Name: "a unit test not reported", Case: "unit", Law: "registration only", Corrupt: dropFirst},
		{Name: "an imported registration a line late", Case: "imported", Law: "registration only", Corrupt: shiftLine},
		{Name: "a clean registration reported", Case: "clean", Law: "registration only", Corrupt: func(goracle.Trace[reports]) goracle.Trace[reports] {
			return observed(reports{{File: regRoles[0], Line: strings.Count(regHeader, "\n") + 2, ID: "unitTest"}})
		}},
	},
}

func TestRegistrationOnly(t *testing.T) { registrationOnly.Run(t) }
