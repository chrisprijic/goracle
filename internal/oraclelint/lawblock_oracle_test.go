// This oracle owns oracle/law-block's promise that every oracle file opens
// with a law block whose contract shows the public API, checked on the
// reports one lint of one rendered file gives. It owns rule_lawblock.go.
//
//	oraclelint.Lint(opts, ".") // → missingLawBlock at 1:1 when an oracle file has no comment before its first declaration
//	oraclelint.Lint(opts, ".") // → missingContract at the block's first line when no code block has an arrow line
//	oraclelint.Lint(opts, ".") // → contractNotPublic `assert` on a contract line that calls assert.Equal
//	oraclelint.Lint(opts, ".") // → nothing for a file that declares no goracle.Property literal
//
// Why does an indented line with no arrow draw contractNotPublic? Two
// indented runs joined by an empty comment line are one code block, so an
// arrow in the second run makes the first run's lines contract lines too.
//
// Three parts make the rule. The oracle file is a file that writes a
// goracle.Property literal, whatever its name. The law block is the package
// doc comment, or else the first comment group before the first declaration
// that holds more than directives. The contract is each code block of that
// group, fenced or (in // comments) indented, that has an arrow line: code,
// then a comment that starts with →. A contract line's code is its text
// before the first // outside a string.
//
// The laws (docs/lint.md, law-block): missingLawBlock at line 1 exactly when
// an oracle file has no law block; missingContract at the block's first
// line exactly when no code block of it has an arrow line; contractNotPublic
// once per contract line whose code uses a test helper or assertion, naming
// it. A helper name in a string, after the //, inside a longer name, or as a
// member is no use. A fourth law bounds one lint of a rendered file at two
// seconds, as the upstream budget law does.
//
// The model predicts every report from the rendering plan alone: the role,
// what comes before the first declaration, the comment style, the parts of
// the block and their lines. The driver renders one file into a fresh module,
// runs Lint under the strict config, and keeps the rule's reports.
//
// Limits: one file per module and one property literal. Doc comments of
// declarations other than the first are not generated. The budget law
// measures wall time on the machine that runs it.
package oraclelint_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

// The history: one file's role, what precedes its first declaration, and
// the law block's parts.
type lawFile struct {
	Role     int // roleOracle, rolePlain, roleProduction, roleCompanion
	Lead     int // leadNone ... leadAfterDecl
	Block    bool
	Later    bool
	Unclosed bool
	Parts    []lawPart
}

type lawPart struct {
	Fenced, Join bool
	Lines        []codeLine
}

type codeLine struct{ Call, Arrow int }

const (
	roleOracle = iota
	rolePlain
	roleProduction
	roleCompanion
)

const (
	leadNone         = iota // nothing before package
	leadDirective           // only //go:build before package
	leadDoc                 // the package doc comment
	leadDetached            // a group above package, after a blank line
	leadBeforeImport        // a group between package and import
	leadAfterDecl           // a group after import, the first declaration
)

// contractCalls are the code sides a contract line can have, with the
// helper the rule must name. The last six are no use (docs/lint.md).
var contractCalls = []struct{ code, helper string }{
	{"q.Spend(4)", ""},
	{`t.Errorf("x")`, "t.Errorf"},
	{"tb.Fatal()", "tb.Fatal"},
	{"assert.Equal(a, b)", "assert"},
	{"require.NoError(err)", "require"},
	{`r.Observe("c", v)`, "Observe"},
	{`r.Reach("s")`, "Reach"},
	{"p.Evaluate(h)", "Evaluate"},
	{"reflect.DeepEqual(a, b)", "reflect.DeepEqual"},
	{"cmp.Diff(a, b)", "cmp.Diff"},
	{"goracle.Exact(a, b)", "goracle.Exact"},
	{`q.Name("assert(x)")`, ""},
	{"myassert(x)", ""},
	{"x.assert(y)", ""},
	{"Observe(x)", ""},
	{"f := goracle.Exact", ""},
	{`st.Errorf("x")`, ""},
}

const (
	arrowNone   = iota
	arrowSpaced // code // → ok
	arrowTight  // code //→ ok
	arrowString // the arrow sits inside a string: no arrow
	arrowHelper // code // → assert(x): a helper after // is no use
)

var arrowText = []string{"", " // → ok", " //→ ok", `; _ = "// → no"`, " // → assert(x) holds"}

func (l codeLine) text() string { return contractCalls[l.Call].code + arrowText[l.Arrow] }

func (l codeLine) arrow() bool {
	return l.Arrow == arrowSpaced || l.Arrow == arrowTight || l.Arrow == arrowHelper
}

// render writes the file and returns its name.
func (h lawFile) render() (string, string) {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	switch h.Lead {
	case leadDirective:
		line("//go:build go1.21")
		line("")
	case leadDoc:
		h.writeBlock(line)
	case leadDetached:
		h.writeBlock(line)
		line("")
	}
	pkg, name := "fixture_test", "quota_oracle_test.go"
	switch h.Role {
	case rolePlain:
		name = "quota_test.go"
	case roleProduction:
		pkg, name = "fixture", "quota.go"
	case roleCompanion:
		name = "support_oracle_test.go"
	}
	line("package " + pkg)
	line("")
	if h.Lead == leadBeforeImport {
		h.writeBlock(line)
		line("")
	}
	if h.Later {
		line("// ```")
		line("// assert.Equal(a, b) // → later")
		line("// ```")
		line("")
	}
	line(`import "github.com/chrisprijic/goracle"`)
	line("")
	if h.Lead == leadAfterDecl {
		h.writeBlock(line)
		line("")
	}
	if h.Role == roleCompanion {
		line("var _ goracle.Property[int, int]")
	} else {
		line("var _ = goracle.Property[int, int]{}")
	}
	return name, b.String()
}

func (h lawFile) writeBlock(line func(string)) {
	prefix := "// "
	if h.Block {
		line("/*")
		prefix = ""
	}
	text := func(s string) {
		if s == "" && !h.Block {
			line("//")
			return
		}
		line(prefix + s)
	}
	text("This oracle owns quota.go#Quota.Spend.")
	for i, part := range h.Parts {
		if i > 0 && part.Join {
			text("")
		} else {
			text("Prose.")
		}
		if part.Fenced {
			text("```")
		}
		for _, l := range part.Lines {
			if part.Fenced {
				text(l.text())
			} else if h.Block {
				line("\t" + l.text())
			} else {
				line("//\t" + l.text())
			}
		}
		if part.Fenced && !(h.Unclosed && i == len(h.Parts)-1) {
			text("```")
		}
	}
	text("End.")
	if h.Block {
		line("*/")
	}
}

// The model reads the plan. These helpers state where things land.

// declares: only a goracle.Property literal makes an oracle file here.
func (h lawFile) declares() bool { return h.Role != roleCompanion }

// blockStart is the first line of the law block, or 0 when there is none.
// The law block is the first group before the first declaration with text:
// the lead block, else the later group (docs/lint.md, law-block).
func (h lawFile) blockStart() int {
	switch h.Lead {
	case leadDoc, leadDetached:
		return 1
	case leadBeforeImport:
		return 3
	}
	if h.Later {
		if h.Lead == leadDirective {
			return 5
		}
		return 3
	}
	return 0
}

// contractLines lists the lead block's contract lines with their offsets
// from the block's first line. The opening prose is offset 0, or offset 1
// below a /* line. A code block is a contract when one line has an arrow.
func (h lawFile) contractLines() (lines []codeLine, at []int, any bool) {
	n := 1 // the prose line
	if h.Block {
		n = 2 // the /* line, then the prose
	}
	type block struct {
		lines []codeLine
		at    []int
	}
	var blocks []block
	prevIndented := false
	for i, part := range h.Parts {
		n++ // separator: prose or an empty line
		joined := i > 0 && part.Join && prevIndented && !part.Fenced && !h.Block
		if part.Fenced {
			n++ // opening fence
		}
		if !joined && (part.Fenced || !h.Block) {
			blocks = append(blocks, block{})
		}
		for _, l := range part.Lines {
			if part.Fenced || !h.Block {
				last := &blocks[len(blocks)-1]
				last.lines = append(last.lines, l)
				last.at = append(last.at, n)
			}
			n++
		}
		if part.Fenced && !(h.Unclosed && i == len(h.Parts)-1) {
			n++
		}
		prevIndented = !part.Fenced
	}
	for _, b := range blocks {
		if slices.ContainsFunc(b.lines, codeLine.arrow) {
			any = true
			lines, at = append(lines, b.lines...), append(at, b.at...)
		}
	}
	return lines, at, any
}

// file names the rendered file, for the model.
func (h lawFile) file() string { name, _ := h.render(); return name }

func expectLawBlock(h lawFile) goracle.Trace[reports] {
	rs := reports{}
	if h.declares() && h.blockStart() == 0 {
		rs = append(rs, report{File: h.file(), Line: 1, ID: "missingLawBlock"})
	}
	return observed(rs)
}

// The contract laws read the lead block only when it is the law block; the
// later group is a fixed fence with an arrow and an assert line.
func expectContract(h lawFile) goracle.Trace[reports] {
	rs := reports{}
	start := h.blockStart()
	if !h.declares() || start == 0 || !h.leadIsBlock() {
		return observed(rs)
	}
	if _, _, ok := h.contractLines(); !ok {
		rs = append(rs, report{File: h.file(), Line: start, ID: "missingContract"})
	}
	return observed(rs)
}

func expectPublic(h lawFile) goracle.Trace[reports] {
	rs := reports{}
	start := h.blockStart()
	if !h.declares() || start == 0 {
		return observed(rs)
	}
	if !h.leadIsBlock() {
		return observed(reports{{File: h.file(), Line: start + 1, ID: "contractNotPublic", Arg: "assert"}})
	}
	lines, at, _ := h.contractLines()
	for i, l := range lines {
		if helper := contractCalls[l.Call].helper; helper != "" {
			rs = append(rs, report{File: h.file(), Line: start + at[i], ID: "contractNotPublic", Arg: helper})
		}
	}
	return observed(rs)
}

func (h lawFile) leadIsBlock() bool {
	return h.Lead == leadDoc || h.Lead == leadDetached || h.Lead == leadBeforeImport
}

// The driver renders the file and keeps one message id of the rule.
func lawDriver(id string) goracle.Driver[lawFile, reports] {
	return func(h lawFile, r *goracle.Recorder[reports]) error {
		name, src := h.render()
		keep := ofRule("law-block", id == "contractNotPublic")
		rs, err := lintFixture("fixture", map[string]string{name: src}, oraclelint.Options{}, func(d oraclelint.Diagnostic) (report, bool) {
			rep, ok := keep(d)
			return rep, ok && d.ID == id
		})
		if err != nil {
			return err
		}
		r.Observe("reports", rs)
		return nil
	}
}

func generateLawFile(t *goracle.Tape) lawFile {
	h := lawFile{Role: t.Intn(4), Lead: t.Intn(6), Block: t.Bool(), Later: t.Bool(), Unclosed: t.Bool()}
	h.Parts = make([]lawPart, t.Intn(4))
	for i := range h.Parts {
		p := lawPart{Fenced: t.Bool(), Join: t.Bool(), Lines: make([]codeLine, 1+t.Intn(3))}
		for j := range p.Lines {
			p.Lines[j] = codeLine{Call: t.Intn(len(contractCalls)), Arrow: t.Intn(len(arrowText))}
		}
		h.Parts[i] = p
	}
	return h
}

// Each state is a predicate over the plan, and each has a construction.
func lawStates(h lawFile, _, _ goracle.Trace[reports]) []string {
	var s []string
	_, _, contract := h.contractLines()
	switch {
	case !h.declares():
		s = append(s, "companion")
	case h.blockStart() == 0:
		s = append(s, "no law block")
	case !h.leadIsBlock():
		s = append(s, "later group is the law block")
	case !contract:
		s = append(s, "no contract")
	default:
		s = append(s, "contract")
	}
	for i := 1; i < len(h.Parts); i++ {
		if h.Parts[i].Join && !h.Parts[i].Fenced && !h.Parts[i-1].Fenced && !h.Block {
			s = append(s, "joined runs")
		}
	}
	return s
}

var lawStatesList = []string{"companion", "no law block", "later group is the law block", "no contract", "contract", "joined runs"}

var lawConstructed = []goracle.Construction[lawFile]{
	{Name: "companion", Enters: []string{"companion"}, Build: func(h lawFile) lawFile { h.Role = roleCompanion; return h }},
	{Name: "bare", Enters: []string{"no law block"}, Build: func(h lawFile) lawFile {
		h.Role, h.Lead, h.Later = h.Role%3, []int{leadNone, leadDirective, leadAfterDecl}[h.Lead%3], false
		return h
	}},
	{Name: "later", Enters: []string{"later group is the law block"}, Build: func(h lawFile) lawFile {
		h.Role, h.Lead, h.Later = h.Role%3, []int{leadNone, leadDirective, leadAfterDecl}[h.Lead%3], true
		return h
	}},
	{Name: "prose only", Enters: []string{"no contract"}, Build: func(h lawFile) lawFile {
		h.Role, h.Lead = h.Role%3, leadDoc+h.Lead%3
		for i := range h.Parts {
			for j := range h.Parts[i].Lines {
				h.Parts[i].Lines[j].Arrow = []int{arrowNone, arrowString}[j%2]
			}
		}
		return h
	}},
	{Name: "asserting contract", Enters: []string{"contract"}, Build: func(h lawFile) lawFile {
		h.Role, h.Lead = h.Role%3, leadDoc+h.Lead%3
		h.Parts = append(h.Parts, lawPart{Fenced: true, Lines: []codeLine{{Call: 3, Arrow: arrowSpaced}}})
		h.Unclosed = false
		return h
	}},
	{Name: "joined", Enters: []string{"contract", "joined runs"}, Build: func(h lawFile) lawFile {
		h.Role, h.Lead, h.Block = h.Role%3, leadDoc+h.Lead%3, false
		h.Parts = append(h.Parts,
			lawPart{Lines: []codeLine{{Call: 1, Arrow: arrowNone}}},
			lawPart{Join: true, Lines: []codeLine{{Call: 0, Arrow: arrowTight}}})
		return h
	}},
}

const lawAuthority = "docs/lint.md, law-block; goracle-design step 1 (the law block opens the file, and its contract is call // → result lines in the public API); upstream tests/law-block-oracle.property.test.js at ef99779."

// The three report laws share the history, its states, and the driver
// step; each model predicts one message id of the rule.
var lawBlockLaw = goracle.Property[lawFile, reports]{
	ID: "lint.law-block.law-block",
	Law: goracle.Law{Name: "law block", Authority: lawAuthority, Limits: lawLimits,
		Statement: "For every oracle file, missingLawBlock is reported at line 1 exactly when no comment group with text precedes its first declaration."},
	Owns:     []string{"rule_lawblock.go"},
	Generate: generateLawFile, Runs: 100, Seeds: []uint64{2026121301},
	States: lawStatesList, Constructed: lawConstructed, Reached: lawStates,
	Model:  expectLawBlock,
	Driver: lawDriver("missingLawBlock"),
	Calibrations: []goracle.Calibration[lawFile, reports]{
		{Name: "the law block reports dropped", Case: "bare", Law: "law block", Corrupt: dropFirst},
		{Name: "the law block reports a line late", Case: "bare", Law: "law block", Corrupt: shiftLine},
	},
}

var contractLaw = goracle.Property[lawFile, reports]{
	ID: "lint.law-block.contract",
	Law: goracle.Law{Name: "contract", Authority: lawAuthority, Limits: lawLimits,
		Statement: "For every oracle file with a law block, missingContract is reported at the block's first line exactly when no code block of it has an arrow line."},
	Owns:     []string{"rule_lawblock.go"},
	Generate: generateLawFile, Runs: 100, Seeds: []uint64{2026121302},
	States: lawStatesList, Constructed: lawConstructed, Reached: lawStates,
	Model:  expectContract,
	Driver: lawDriver("missingContract"),
	Calibrations: []goracle.Calibration[lawFile, reports]{
		{Name: "the contract reports dropped", Case: "prose only", Law: "contract", Corrupt: dropFirst},
		{Name: "the contract reports a line late", Case: "prose only", Law: "contract", Corrupt: shiftLine},
	},
}

var publicContractLaw = goracle.Property[lawFile, reports]{
	ID: "lint.law-block.public-contract",
	Law: goracle.Law{Name: "public contract", Authority: lawAuthority, Limits: lawLimits,
		Statement: "For every line of a contract, contractNotPublic is reported once, naming the helper, exactly when the line's code uses a test helper or assertion."},
	Owns:     []string{"rule_lawblock.go"},
	Generate: generateLawFile, Runs: 100, Seeds: []uint64{2026121303},
	States: lawStatesList, Constructed: lawConstructed, Reached: lawStates,
	Model:  expectPublic,
	Driver: lawDriver("contractNotPublic"),
	Calibrations: []goracle.Calibration[lawFile, reports]{
		{Name: "the public contract reports dropped", Case: "joined", Law: "public contract", Corrupt: dropFirst},
		{Name: "the public contract reports a line late", Case: "joined", Law: "public contract", Corrupt: shiftLine},
	},
}

const lawLimits = "One file per module, one property literal, up to three block parts of up to three lines."

// The budget law: every rendered file, made 64 times longer, lints in
// two seconds. The model owes true; the driver times the lint.
var lawBudget = goracle.Property[lawFile, bool]{
	ID: "lint.law-block.budget",
	Law: goracle.Law{Name: "budget", Statement: "For every rendered file, one lint with the strict config finishes within 2000 ms.",
		Authority: lawAuthority, Limits: "Wall time on the machine that runs the oracle; parts repeated 64 times."},
	Owns:     []string{"rule_lawblock.go"},
	Generate: generateLawFile,
	Runs:     25,
	Seeds:    []uint64{2026121304},
	Model: func(lawFile) goracle.Trace[bool] {
		return goracle.Trace[bool]{{Checkpoint: "within budget", Value: true}}
	},
	Driver: func(h lawFile, r *goracle.Recorder[bool]) error {
		for range 6 {
			h.Parts = append(h.Parts, h.Parts...)
		}
		name, src := h.render()
		start := time.Now()
		if _, err := lintFixture("fixture", map[string]string{name: src}, oraclelint.Options{}, ofRule("law-block", false)); err != nil {
			return err
		}
		r.Observe("within budget", time.Since(start) <= 2*time.Second)
		return nil
	},
	Calibrations: []goracle.Calibration[lawFile, bool]{
		{Name: "a lint over the budget", Law: "budget", Corrupt: func(tr goracle.Trace[bool]) goracle.Trace[bool] {
			return goracle.Trace[bool]{{Checkpoint: "within budget", Value: false}}
		}},
	},
}

func TestLawBlockLaw(t *testing.T)      { lawBlockLaw.Run(t) }
func TestLawBlockContract(t *testing.T) { contractLaw.Run(t) }
func TestLawBlockPublic(t *testing.T)   { publicContractLaw.Run(t) }
func TestLawBlockBudget(t *testing.T)   { lawBudget.Run(t) }
