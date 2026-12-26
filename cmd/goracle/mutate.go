package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/internal/tool"
)

func (r *runner) load(graph *ownership.Graph, decl map[string][]string) (map[string][]byte, []mutation, error) {
	cmd := tool.Command(r.ctx, r.pkg, "go", "list", "-json", ".")
	b, err := cmd.Output()
	if err != nil {
		return nil, nil, refuse("Pass --package a directory where go list finds one Go package.", "go list in %s failed: %v", r.pkg, stderrOf(err))
	}
	var pkg struct{ GoFiles []string }
	if err = json.Unmarshal(b, &pkg); err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{}
	for _, name := range r.sources {
		if !slices.Contains(pkg.GoFiles, name) || files[name] != nil {
			return nil, nil, refuse("Pass --source each Go file of the package once, as the current build includes it.", "--source %s is not an active Go source file of the package, or is named twice", name)
		}
		data, err := os.ReadFile(filepath.Join(r.pkg, name))
		if err != nil {
			return nil, nil, err
		}
		files[name] = data
	}
	authored, err := readAuthored(r.mutants, files)
	if err != nil {
		return nil, nil, err
	}
	overlay, sites, err := instrument.Build(graph, files)
	if err != nil {
		return nil, nil, err
	}
	var all []mutation
	for _, s := range sites {
		all = append(all, mutation{ID: s.ID, Key: s.Key, File: s.File, Function: s.Function, Line: s.Line, EndLine: s.EndLine, Column: s.Column, Operator: s.Operator, Original: s.Original, Replacement: s.Replacement, Evidence: s.Evidence, Outside: s.Outside})
	}
	all = append(all, authored...)
	// A run that owns no declaration of a selected source would read every
	// mutant as uncovered (analysis.mjs lines 364 to 371).
	var entries []string
	for _, owns := range decl {
		entries = append(entries, owns...)
	}
	if !slices.ContainsFunc(r.sources, func(file string) bool { return graph.OwnsAny(entries, file) }) {
		return nil, nil, refuse("Add an Owns entry for a function of a --source file to the property that judges it.", "no test owns any selected source: no function of a --source file has an owner")
	}
	selected, err := r.selectMutations(all)
	if err != nil {
		return nil, nil, err
	}
	// The packages the package imports, whose files the store's fingerprint
	// covers.
	imported := map[string]bool{}
	for _, p := range ownership.SourceOf(graph, r.sources[0]).Package.Imports() {
		imported[p.Path()] = true
	}
	// An authored mutant's copy is instrumented with no site active, so that
	// it counts work and a spin past the work limit is cut, as an operator
	// mutant's copy is (check.mjs:3600-3645). A patch that does not
	// type-check is built as written, so that its build error is the
	// mutant's setup-error.
	for i, m := range selected {
		if !m.authored() || m.patch == nil {
			continue
		}
		patched, err := graph.Patched(m.File, m.patch)
		if err != nil {
			selected[i].overlay = maps.Clone(overlay)
			selected[i].overlay[m.File] = m.patch
			continue
		}
		for _, p := range ownership.SourceOf(patched, m.File).Package.Imports() {
			selected[i].foreign = selected[i].foreign || !imported[p.Path()]
		}
		sources := maps.Clone(files)
		sources[m.File] = m.patch
		if selected[i].overlay, _, err = instrument.Build(patched, sources); err != nil {
			return nil, nil, fmt.Errorf("instrumenting authored mutant %s: %w", m.ID, err)
		}
		// Build leaves out a file without a site, such as one of constants.
		if selected[i].overlay[m.File] == nil {
			selected[i].overlay[m.File] = m.patch
		}
	}
	return overlay, selected, nil
}
