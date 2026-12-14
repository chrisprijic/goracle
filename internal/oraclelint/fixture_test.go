package oraclelint_test

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

// report is one diagnostic as the oracles in this package compare it.
type report struct {
	File string `json:",omitempty"`
	Line int
	ID   string
	Arg  string `json:",omitempty"`
}

type reports = []report

var quoted = regexp.MustCompile("`([^`]*)`")

// firstQuoted is the first backticked span of a message: the argument of
// every message whose template starts with one.
func firstQuoted(d oraclelint.Diagnostic) string {
	if m := quoted.FindStringSubmatch(d.Message); m != nil {
		return m[1]
	}
	return ""
}

func sortReports(rs reports) reports {
	slices.SortFunc(rs, func(a, b report) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Arg, b.Arg))
	})
	return rs
}

// lintFixture renders files into a fresh module named module and lints it.
// keep turns each diagnostic of interest into a report.
func lintFixture(module string, files map[string]string, opts oraclelint.Options, keep func(oraclelint.Diagnostic) (report, bool)) (reports, error) {
	dir, err := os.MkdirTemp("", "oraclelint-oracle-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	files = maps(files, "go.mod", "module "+module+"\n\ngo 1.23\n")
	for name, src := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			return nil, err
		}
	}
	opts.Dir = dir
	ds, failure := safeLint(opts)
	if failure != "" {
		return nil, fmt.Errorf("lint: %s", strings.ReplaceAll(failure, dir, "$DIR"))
	}
	out := reports{}
	for _, d := range ds {
		if r, ok := keep(d); ok {
			out = append(out, r)
		}
	}
	return sortReports(out), nil
}

func maps(m map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for key, value := range m {
		out[key] = value
	}
	return out
}

func safeLint(opts oraclelint.Options) (ds []oraclelint.Diagnostic, failure string) {
	defer func() {
		if p := recover(); p != nil {
			failure = fmt.Sprint("panic: ", p)
		}
	}()
	ds, err := oraclelint.Lint(opts, "./...")
	if err != nil {
		return nil, err.Error()
	}
	return ds, ""
}

// ofRule keeps the reports of one rule, with the message's first argument
// when withArg is set.
func ofRule(rule string, withArg bool) func(oraclelint.Diagnostic) (report, bool) {
	return func(d oraclelint.Diagnostic) (report, bool) {
		r := report{File: filepath.ToSlash(d.File), Line: d.Line, ID: d.ID}
		if withArg {
			r.Arg = firstQuoted(d)
		}
		return r, d.Rule == "oracle/"+rule
	}
}

// One checkpoint carries every oracle's reports.
func observed(rs reports) goracle.Trace[reports] {
	return goracle.Trace[reports]{{Checkpoint: "reports", Value: sortReports(rs)}}
}

// dropFirst and shiftLine are the wrong answers the calibrations inject: a
// report missing, and every report a line late.
func dropFirst(tr goracle.Trace[reports]) goracle.Trace[reports] {
	out := slices.Clone(tr)
	out[0].Value = slices.Clone(out[0].Value)[1:]
	return out
}

func shiftLine(tr goracle.Trace[reports]) goracle.Trace[reports] {
	out := slices.Clone(tr)
	moved := slices.Clone(out[0].Value)
	for i := range moved {
		moved[i].Line++
	}
	out[0].Value = moved
	return out
}
