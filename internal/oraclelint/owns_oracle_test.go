// This oracle owns oracle/owns's promise that every goracle.Property names
// the production code it answers for, in a form the gap check accepts,
// checked on the reports one lint of one rendered package gives. It owns
// rule_owns.go.
//
//	oraclelint.Lint(opts, ".") // → missingOwns at a Property literal with no Owns key
//	oraclelint.Lint(opts, ".") // → emptyOwns where Owns reads as a list with no entries
//	oraclelint.Lint(opts, ".") // → unknownOwner `quota.go#Quota`: a type is not a unit
//	oraclelint.Lint(opts, ".") // → nothing for Owns: ownerList(), a list the rule cannot read
//
// Why is Owns: emptyList reported at package level and not inside a function
// whose parameter is named emptyList? The rule reads the file, not the run.
// A package variable shows what it holds, but a parameter may carry entries
// at run time, so the rule reports only a list that shows no entry can be
// there.
//
// Two parts make the rule. The literal is a goracle.Property composite
// literal, through an alias or behind &. Its list is read through
// variables, constants, append, slices.Concat, and slices.Clone; any other
// part makes the list opaque. An entry is accepted when it names a
// production file of the package that this platform builds, and, after #,
// a function, method, package variable, or constant that file declares.
//
// The laws (docs/lint.md, owns, and docs/ownership.md, entry forms): for
// every Property literal, missingOwns at the literal exactly when it has no
// Owns key; emptyOwns at the value exactly when the list reads with no
// entries and no opaque part; unknownOwner once per read entry that
// ownership would refuse, naming the entry and the reason. A literal of
// another type with an Owns field is never reported. A budget law bounds one
// lint at two seconds.
//
// The model predicts each report from the plan alone: each site's list form,
// literal spelling, and placement. The driver renders one site per line in
// an oracle file beside fixed production files, runs Lint under the strict
// config, and keeps the rule's reports.
//
// Limits: entries built by string concatenation are not read by the rule
// and not generated. A file excluded only on another platform is not
// generated, so the result does not depend on the platform.
package oraclelint_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type ownsFile struct{ Sites []ownsSite }

type ownsSite struct {
	Form, Type, Place int
}

// ownsForms are the Owns spellings, with the outcome the ownership rules
// give each: "" accepted, "missing", "empty", "opaque", or the refused
// entries with their reasons. shadowed marks a form that reads emptyList.
var ownsForms = []struct {
	text     string
	outcome  string
	refused  []string
	shadowed bool
}{
	{text: `ID: "p"`, outcome: "missing"},
	{text: ``, outcome: "missing"},
	{text: `Owns: []string{}`, outcome: "empty"},
	{text: `Owns: nil`, outcome: "empty"},
	{text: `Owns: emptyList`, outcome: "empty", shadowed: true},
	{text: `Owns: append(emptyList)`, outcome: "empty", shadowed: true},
	{text: `Owns: slices.Clone(emptyList)`, outcome: "empty", shadowed: true},
	{text: `Owns: slices.Concat(emptyList, nil)`, outcome: "empty", shadowed: true},
	{text: `Owns: ownerList()`, outcome: "opaque"},
	{text: `Owns: fullList`},
	{text: `Owns: []string{fileEntry}`},
	{text: `Owns: []string{"quota.go", "quota.go#New", "quota.go#Quota.Spend"}`},
	{text: `Owns: []string{"quota.go#Stack.Push", "quota.go#limit", "quota.go#budget", "quota.go#init"}`},
	{text: `Owns: []string{"quota.go#Quota"}`, refused: []string{"quota.go#Quota | names no unit that quota.go declares"}},
	{text: `Owns: []string{"quota.go#_"}`, refused: []string{"quota.go#_ | names no unit that quota.go declares"}},
	{text: `Owns: []string{"quota.go#Nope", "quota.go#New"}`, refused: []string{"quota.go#Nope | names no unit that quota.go declares"}},
	{text: `Owns: []string{"missing.go"}`, refused: []string{"missing.go | names no Go source file in this directory"}},
	{text: `Owns: []string{"quota_test.go"}`, refused: []string{"quota_test.go | names a test file, which the gap check never mutates"}},
	{text: `Owns: []string{"sub/quota.go", "quota.go#"}`, refused: []string{"quota.go# | is not of the form file.go or file.go#Unit", "sub/quota.go | is not of the form file.go or file.go#Unit"}},
	{text: `Owns: []string{"ignored.go#Hidden"}`, refused: []string{"ignored.go#Hidden | names a file that this platform does not build"}},
	{text: `Owns: append([]string{"quota.go#New"}, "quota.go#Quota.Spend.Extra")`, refused: []string{"quota.go#Quota.Spend.Extra | is not of the form file.go or file.go#Unit"}},
}

// The literal spellings. The last is a wrapper of the project's, not a
// Property: only goracle.Property is read.
var ownsTypes = []string{"goracle.Property[int, int]", "prop", "&goracle.Property[int, int]", "gr.Property[int, int]", "options"}

const (
	placeTop    = iota // var _ = literal
	placeFunc          // inside a function
	placeShadow        // inside a function whose parameter is named emptyList
)

const ownsHeader = `package fixture_test

import (
	"slices"

	"github.com/chrisprijic/goracle"
	gr "github.com/chrisprijic/goracle"
)

type prop = goracle.Property[int, int]

type options struct{ Owns []string }

var emptyList = []string{}

var fullList = []string{"quota.go#New"}

const fileEntry = "quota.go"

func ownerList() []string { return nil }

var _ = slices.Clone[[]string]
var _ = gr.Exact[int]
`

// ownsHeaderLines is the line count of the header: sites start below it.
var ownsHeaderLines = strings.Count(ownsHeader, "\n")

const ownsProduction = `package fixture

const limit = 3

var budget = 1

var _ = limit

type Quota struct{}

func New() *Quota { return nil }

func (q *Quota) Spend() {}

type Stack[T any] struct{}

func (s *Stack[T]) Push(v T) {}

func init() {}
`

func (s ownsSite) line() string {
	lit := ownsTypes[s.Type] + "{" + ownsForms[s.Form].text + "}"
	switch s.Place {
	case placeFunc:
		return "func _() { _ = " + lit + " }"
	case placeShadow:
		return "func _(emptyList []string) { _ = " + lit + " }"
	}
	return "var _ = " + lit
}

func (h ownsFile) files() map[string]string {
	var b strings.Builder
	b.WriteString(ownsHeader)
	for _, s := range h.Sites {
		b.WriteString(s.line() + "\n")
	}
	return map[string]string{
		"quota.go":             ownsProduction,
		"ignored.go":           "//go:build ignore\n\npackage fixture\n\nfunc Hidden() {}\n",
		"quota_test.go":        "package fixture\n\nfunc helper() {}\n",
		"quota_oracle_test.go": b.String(),
	}
}

// expectOwns reads each site's form. Rules, with their authority:
// a wrapper is no Property (docs/lint.md, owns: the rule reads
// goracle.Property); a parameter named emptyList hides the package variable
// and makes the list opaque (upstream law lint.owns); every refused entry is
// reported once with ownership's reason (docs/ownership.md).
func expectOwns(h ownsFile) goracle.Trace[reports] {
	rs := reports{}
	for i, s := range h.Sites {
		if s.Type == len(ownsTypes)-1 {
			continue
		}
		form := ownsForms[s.Form]
		at := report{File: "quota_oracle_test.go", Line: ownsHeaderLines + i + 1}
		outcome := form.outcome
		if form.shadowed && s.Place == placeShadow {
			outcome = "opaque"
		}
		switch outcome {
		case "missing", "empty":
			at.ID = map[string]string{"missing": "missingOwns", "empty": "emptyOwns"}[outcome]
			rs = append(rs, at)
		}
		for _, r := range form.refused {
			at.ID, at.Arg = "unknownOwner", r
			rs = append(rs, at)
		}
	}
	return observed(rs)
}

// ownsReport keeps the rule's reports, with an unknownOwner's entry and
// the reason ownership gives.
func ownsReport(d oraclelint.Diagnostic) (report, bool) {
	r, ok := ofRule("owns", false)(d)
	if ok && d.ID == "unknownOwner" {
		_, rest, _ := strings.Cut(d.Message, "` ")
		reason, _, _ := strings.Cut(rest, ", so the gap check")
		r.Arg = firstQuoted(d) + " | " + reason
	}
	return r, ok
}

func driveOwns(h ownsFile, r *goracle.Recorder[reports]) error {
	rs, err := lintFixture("fixture", h.files(), oraclelint.Options{}, ownsReport)
	if err != nil {
		return err
	}
	r.Observe("reports", rs)
	return nil
}

// Each site draws its form, spelling, and placement independently, so
// every form meets every spelling and both scopes.
func generateOwns(t *goracle.Tape) ownsFile {
	h := ownsFile{Sites: make([]ownsSite, 1+t.Intn(6))}
	for i := range h.Sites {
		h.Sites[i] = ownsSite{Form: t.Intn(len(ownsForms)), Type: t.Intn(len(ownsTypes)), Place: t.Intn(3)}
	}
	return h
}

func ownsStates(h ownsFile, _, want goracle.Trace[reports]) []string {
	var s []string
	for _, r := range want[0].Value {
		s = append(s, r.ID)
	}
	for _, site := range h.Sites {
		switch {
		case site.Type == len(ownsTypes)-1:
			s = append(s, "wrapper")
		case ownsForms[site.Form].shadowed && site.Place == placeShadow:
			s = append(s, "shadowing parameter")
		case ownsForms[site.Form].outcome == "opaque":
			s = append(s, "opaque list")
		}
	}
	return s
}

// add appends a site of the given form, keeping the drawn spelling unless
// it is the wrapper.
func add(form, place int) func(ownsFile) ownsFile {
	return func(h ownsFile) ownsFile {
		typ := h.Sites[0].Type % (len(ownsTypes) - 1)
		h.Sites = append(h.Sites, ownsSite{Form: form, Type: typ, Place: place})
		return h
	}
}

var ownsConstructed = []goracle.Construction[ownsFile]{
	{Name: "missing", Enters: []string{"missingOwns"}, Build: add(0, placeTop)},
	{Name: "empty", Enters: []string{"emptyOwns"}, Build: add(4, placeFunc)},
	{Name: "refused", Enters: []string{"unknownOwner"}, Build: add(13, placeTop)},
	{Name: "opaque", Enters: []string{"opaque list"}, Build: add(8, placeTop)},
	{Name: "shadow", Enters: []string{"shadowing parameter"}, Build: add(4, placeShadow)},
	{Name: "wrapper", Enters: []string{"wrapper"}, Build: func(h ownsFile) ownsFile {
		h.Sites = append(h.Sites, ownsSite{Form: 2, Type: len(ownsTypes) - 1, Place: h.Sites[0].Place})
		return h
	}},
}

const ownsAuthority = "docs/lint.md, owns, and docs/ownership.md, entry forms; upstream tests/owns-oracle.property.test.js at ef99779 for the parameter rule and the budget."

var ownsLaw = goracle.Property[ownsFile, reports]{
	ID: "lint.owns",
	Law: goracle.Law{Name: "owns", Authority: ownsAuthority,
		Statement: "For every goracle.Property literal, missingOwns is reported at the literal exactly when it has no Owns key, emptyOwns exactly when its list reads with no entries and no opaque part, and unknownOwner once per read entry that ownership refuses, naming the entry and the reason. Other literals are not reported.",
		Limits:    "Up to six sites in one oracle file beside fixed production files. Concatenated entries and platform-specific file names are not generated."},
	Owns:        []string{"rule_owns.go"},
	Generate:    generateOwns,
	Runs:        100,
	Seeds:       []uint64{2026121305},
	States:      []string{"missingOwns", "emptyOwns", "unknownOwner", "opaque list", "shadowing parameter", "wrapper"},
	Constructed: ownsConstructed,
	Reached:     ownsStates,
	Model:       expectOwns,
	Driver:      driveOwns,
	Calibrations: []goracle.Calibration[ownsFile, reports]{
		{Name: "a missing list not reported", Case: "missing", Law: "owns", Corrupt: dropFirst},
		{Name: "an empty list reported a line late", Case: "empty", Law: "owns", Corrupt: shiftLine},
		{Name: "a refused entry with the wrong reason", Case: "refused", Law: "owns", Corrupt: func(tr goracle.Trace[reports]) goracle.Trace[reports] {
			out := slices.Clone(tr)
			rs := slices.Clone(out[0].Value)
			for i := range rs {
				if rs[i].ID == "unknownOwner" {
					rs[i].Arg = "quota.go#Quota | names a type"
					break
				}
			}
			out[0].Value = rs
			return out
		}},
	},
}

// The budget law: every generated package, its sites repeated fifty times,
// lints in two seconds.
var ownsBudget = goracle.Property[ownsFile, bool]{
	ID: "lint.owns.budget",
	Law: goracle.Law{Name: "budget", Authority: ownsAuthority,
		Statement: "For every rendered package, one lint with the strict config finishes within 2000 ms.",
		Limits:    "Wall time on the machine that runs the oracle; sites repeated fifty times."},
	Owns:     []string{"rule_owns.go"},
	Generate: generateOwns,
	Runs:     25,
	Seeds:    []uint64{2026121306},
	Model: func(ownsFile) goracle.Trace[bool] {
		return goracle.Trace[bool]{{Checkpoint: "within budget", Value: true}}
	},
	Driver: func(h ownsFile, r *goracle.Recorder[bool]) error {
		sites := h.Sites
		for range 49 {
			h.Sites = append(h.Sites, sites...)
		}
		start := time.Now()
		if _, err := lintFixture("fixture", h.files(), oraclelint.Options{}, ownsReport); err != nil {
			return err
		}
		r.Observe("within budget", time.Since(start) <= 2*time.Second)
		return nil
	},
	Calibrations: []goracle.Calibration[ownsFile, bool]{
		{Name: "a lint over the budget", Law: "budget", Corrupt: func(goracle.Trace[bool]) goracle.Trace[bool] {
			return goracle.Trace[bool]{{Checkpoint: "within budget", Value: false}}
		}},
	},
}

func TestOwns(t *testing.T)       { ownsLaw.Run(t) }
func TestOwnsBudget(t *testing.T) { ownsBudget.Run(t) }
