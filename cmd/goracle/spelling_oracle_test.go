// This oracle owns how goracle gaps reads --package and --source: every
// spelling of a package directory resolves to the one real directory, and
// every spelling of one of its files to that file's base name, while a file
// outside the directory is refused. It owns options.go#parse.
//
//	--package ../../tmp/link/ --source "./a.go, sub/../b.go" // → package the real dir, sources a.go and b.go
//	--source alias.go                                        // → a.go, when alias.go links to a.go
//	--source ../outside.go                                   // → error: outside the Go package
//	--source out.go                                          // → error, when out.go links outside
//
// Why is a link inside the package refused when its target is outside?
// Mutations are compiled into the package's own files. A source the package
// only reaches through a link is not one of them, so the name resolves first
// and the directory of the result decides.
//
// Two parts decide a source: its spelling resolves against the real package
// directory, through every link, and the resolved file must sit directly
// in that directory.
//
// The law, from docs/gaps.md, Scope: source spelling (--source names active
// Go files of the --package directory relative to it, so any spelling of
// such a file names its base name, and anything else is refused). Upstream
// path-spelling and path-relations have the matching laws for report paths.
// The forward-slash spelling has no Go counterpart.
//
// The model resolves the drawn spellings by the fixture's fixed layout. The
// driver builds that layout in a scratch directory, spells the package and
// sources as drawn, and calls parse.
//
// Limits: one package with two sources, a nested file, an in-package link,
// an escaping link and one file beside the package. Duplicate spellings are
// judged as a set, since docs/gaps.md names no order or multiplicity.
package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// sourceForms spell a source. Each names the file it reaches inside the package,
// or "" for a refusal.
var sourceForms = []struct{ Name, Spelling, Reaches string }{
	{"plain", "a.go", "a.go"},
	{"dot", "./b.go", "b.go"},
	{"absolute", "$PKG/a.go", "a.go"},
	{"dot segments", "sub/../b.go", "b.go"},
	{"padded", " a.go ", "a.go"},
	{"alias", "alias.go", "a.go"},
	{"outside", "../outside.go", ""},
	{"nested", "sub/x.go", ""},
	{"missing", "nope.go", ""},
	{"escaping link", "out.go", ""},
}

type spellHistory struct {
	Relative, Symlink, Trailing bool
	Sources                     []int
}

type parsed struct {
	Package string   `json:",omitempty"`
	Sources []string `json:",omitempty"` // sorted, without repeats
	Refused bool     `json:",omitempty"`
}

func genSpell(t *goracle.Tape) spellHistory {
	h := spellHistory{Relative: t.Bool(), Symlink: t.Bool(), Trailing: t.Bool()}
	for range 1 + t.Intn(3) {
		h.Sources = append(h.Sources, t.Intn(len(sourceForms)))
	}
	return h
}

func expectSpell(h spellHistory) goracle.Trace[parsed] {
	var names []string
	for _, f := range h.Sources {
		if sourceForms[f].Reaches == "" {
			return goracle.Trace[parsed]{{Checkpoint: "parse", Value: parsed{Refused: true}}}
		}
		names = append(names, sourceForms[f].Reaches)
	}
	slices.Sort(names)
	return goracle.Trace[parsed]{{Checkpoint: "parse", Value: parsed{Package: "$PKG", Sources: slices.Compact(names)}}}
}

// layout builds root/pkg with a.go, b.go, sub/x.go, alias.go linking to
// a.go and out.go linking to root/outside.go, plus root/link to root/pkg.
func layout(root string) error {
	pkg := filepath.Join(root, "pkg")
	if err := os.MkdirAll(filepath.Join(pkg, "sub"), 0o700); err != nil {
		return err
	}
	for _, name := range []string{"pkg/a.go", "pkg/b.go", "pkg/sub/x.go", "outside.go"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("package p\n"), 0o600); err != nil {
			return err
		}
	}
	for link, target := range map[string]string{"pkg/alias.go": "a.go", "pkg/out.go": "../outside.go", "link": "pkg"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			return err
		}
	}
	return nil
}

func driveSpell(h spellHistory, r *goracle.Recorder[parsed]) error {
	tmp, err := os.MkdirTemp("", "spelling-oracle-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return err
	}
	if err := layout(root); err != nil {
		return err
	}
	dir := filepath.Join(root, "pkg")
	if h.Symlink {
		dir = filepath.Join(root, "link")
	}
	absolute := dir
	if h.Relative {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		if dir, err = filepath.Rel(wd, dir); err != nil {
			return err
		}
	}
	if h.Trailing {
		dir += string(filepath.Separator)
	}
	var sources []string
	for _, f := range h.Sources {
		sources = append(sources, strings.ReplaceAll(sourceForms[f].Spelling, "$PKG", absolute))
	}
	o, err := parse([]string{"--package", dir, "--source", strings.Join(sources, ",")}, io.Discard)
	if err != nil {
		r.Observe("parse", parsed{Refused: true})
		return nil
	}
	names := slices.Clone(o.sources)
	slices.Sort(names)
	pkg := o.pkg
	if pkg == filepath.Join(root, "pkg") {
		pkg = "$PKG"
	}
	r.Observe("parse", parsed{Package: pkg, Sources: slices.Compact(names)})
	return nil
}

func reachedSpell(h spellHistory, _, _ goracle.Trace[parsed]) []string {
	var out []string
	add := func(ok bool, s string) {
		if ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	add(h.Relative, "relative package")
	add(h.Symlink, "linked package")
	for _, f := range h.Sources {
		add(sourceForms[f].Reaches == "", "refused source")
		add(sourceForms[f].Name == "alias", "linked source")
		add(sourceForms[f].Name == "escaping link", "escaping link")
	}
	return out
}

func formsNamed(names ...string) []int {
	var out []int
	for _, n := range names {
		out = append(out, slices.IndexFunc(sourceForms, func(f struct{ Name, Spelling, Reaches string }) bool { return f.Name == n }))
	}
	return out
}

var sourceSpelling = goracle.Property[spellHistory, parsed]{
	ID: "gaps-source-spelling",
	Law: goracle.Law{Name: "source spelling",
		Statement: "For every spelling of the package directory, relative, linked or with a trailing separator, and every list of source spellings, parse resolves the package to its real directory and each source to the base name of the file it reaches directly in that directory, and refuses the list when any source reaches no such file.",
		Authority: "docs/gaps.md, Scope. Upstream oracle-gaps path-spelling and path-relations.",
		Limits:    "One package with two sources, a nested file, an in-package link, an escaping link and one file beside it. Sources are judged as a set."},
	Owns: []string{"options.go#parse"},
	Cases: []goracle.Case[spellHistory]{
		{Name: "contract example", History: spellHistory{Relative: true, Symlink: true, Trailing: true, Sources: formsNamed("dot", "dot segments", "alias")}},
		{Name: "escaping link", History: spellHistory{Sources: formsNamed("plain", "escaping link")}},
	},
	Generate: genSpell,
	Runs:     60,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"relative package", "linked package", "refused source", "linked source", "escaping link"},
	Constructed: []goracle.Construction[spellHistory]{
		{Name: "every kind", Enters: []string{"relative package", "linked package", "refused source", "linked source", "escaping link"}, Build: func(h spellHistory) spellHistory {
			h.Relative, h.Symlink = true, true
			h.Sources = append(h.Sources, formsNamed("alias", "escaping link")...)
			return h
		}},
	},
	Reached: reachedSpell,
	Model:   expectSpell,
	Driver:  driveSpell,
	Calibrations: []goracle.Calibration[spellHistory, parsed]{
		{Name: "link name kept", Case: "contract example", Law: "source spelling", Corrupt: func(t goracle.Trace[parsed]) goracle.Trace[parsed] {
			t[0].Value.Sources = append(t[0].Value.Sources, "alias.go")
			return t
		}},
		{Name: "escaping link accepted", Case: "escaping link", Law: "source spelling", Corrupt: func(t goracle.Trace[parsed]) goracle.Trace[parsed] {
			t[0].Value = parsed{Package: "$PKG", Sources: []string{"a.go", "out.go"}}
			return t
		}},
		{Name: "package left as spelled", Case: "contract example", Law: "source spelling", Corrupt: func(t goracle.Trace[parsed]) goracle.Trace[parsed] {
			t[0].Value.Package = "../link/"
			return t
		}},
	},
}

func TestSourceSpellingOracle(t *testing.T) { sourceSpelling.Run(t) }
