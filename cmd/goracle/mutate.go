package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
)

func (o options) load(graph *ownership.Graph) (map[string][]byte, []mutation, error) {
	cmd := exec.Command("go", "list", "-json", ".")
	cmd.Dir = o.pkg
	b, err := cmd.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("go list %s: %w", o.pkg, err)
	}
	var pkg struct{ GoFiles []string }
	if err = json.Unmarshal(b, &pkg); err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{}
	for _, name := range o.sources {
		if !slices.Contains(pkg.GoFiles, name) || files[name] != nil {
			return nil, nil, fmt.Errorf("%q must name a distinct active Go source file", name)
		}
		data, err := os.ReadFile(filepath.Join(o.pkg, name))
		if err != nil {
			return nil, nil, err
		}
		files[name] = data
	}
	authored, err := readAuthored(o.mutants, files)
	if err != nil {
		return nil, nil, err
	}
	overlay, sites, err := instrument.Build(graph, files)
	if err != nil {
		return nil, nil, err
	}
	var all []mutation
	for _, s := range sites {
		all = append(all, mutation{ID: s.ID, Key: s.Key, File: s.File, Function: s.Function, Line: s.Line, EndLine: s.EndLine, Column: s.Column, Operator: s.Operator, From: s.From, To: s.To, Evidence: s.Evidence, Outside: s.Outside})
	}
	selected, err := o.selectMutations(append(all, authored...))
	return overlay, selected, err
}
