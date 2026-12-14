package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle/internal/ownership"
)

type mutation struct {
	ID       string `json:"id"`
	Key      string `json:"key"`
	File     string `json:"source"`
	Function string `json:"function"`
	Line     int    `json:"line"`
	EndLine  int    `json:"endLine"`
	Column   int    `json:"column"`
	Operator string `json:"operator"`
	From     string `json:"from"`
	To       string `json:"to"`
	Author   string `json:"author,omitempty"`
	Intent   string `json:"intent,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Outside  string `json:"outside,omitempty"`
	patch    []byte
}

func (m mutation) authored() bool { return m.Operator == "authored" }

func readAuthored(dir string, files map[string][]byte) ([]mutation, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var changes []mutation
	ids := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		b = bytes.TrimSpace(b)
		if len(b) > 0 && b[0] == '{' {
			b = append(append([]byte{'['}, b...), ']')
		}
		var defs []struct{ ID, Source, Find, Replace, Intent, Author string }
		if err := json.Unmarshal(b, &defs); err != nil || defs == nil {
			return nil, refuse(authoredFix, "--mutants %s holds no authored mutant object or array", entry.Name())
		}
		for _, d := range defs {
			if d.ID == "" || d.Source == "" || d.Find == "" || d.Replace == "" || d.Intent == "" || d.Author == "" || ids[d.ID] {
				return nil, refuse(authoredFix, "--mutants %s has a mutant without a unique id, source, find, replace, intent and author", entry.Name())
			}
			ids[d.ID] = true
			src, ok := files[d.Source]
			if !ok {
				continue
			}
			m := mutation{ID: "authored:" + d.ID, Key: d.Source + "#authored:" + d.ID, File: d.Source, Operator: "authored", Author: d.Author, Intent: d.Intent, From: d.Find, To: d.Replace}
			i := bytes.Index(src, []byte(d.Find))
			if i >= 0 && !bytes.Contains(src[i+1:], []byte(d.Find)) {
				m.patch = bytes.Replace(src, []byte(d.Find), []byte(d.Replace), 1)
				m.Line = bytes.Count(src[:i], []byte("\n")) + 1
				m.Column = i - bytes.LastIndexByte(src[:i], '\n')
				m.EndLine = m.Line + strings.Count(d.Find, "\n")
				m.Function = symbolAt(d.Source, src, i)
			}
			changes = append(changes, m)
		}
	}
	return changes, nil
}

const authoredFix = "Give each authored mutant a unique id, source, find, replace, intent and author, " + help + "."

func symbolAt(name string, src []byte, offset int) string {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, name, src, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	pos := fs.File(file.Pos()).Pos(offset)
	for _, d := range file.Decls {
		if pos < d.Pos() || pos >= d.End() {
			continue
		}
		if f, ok := d.(*ast.FuncDecl); ok {
			if f.Recv == nil {
				return f.Name.Name
			}
			return ownership.Receiver(f.Recv.List[0].Type) + "." + f.Name.Name
		}
		if gd, ok := d.(*ast.GenDecl); ok {
			for _, spec := range gd.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok && pos >= v.Pos() && pos < v.End() {
					return v.Names[0].Name
				}
			}
		}
	}
	return ""
}

var hunk = regexp.MustCompile(`(?m)^@@ -[0-9,]+ \+([0-9]+)(?:,([0-9]+))? @@`)

func changedLines(pkg, rev, name string) (map[int]bool, error) {
	cmd := exec.Command("git", "diff", "--no-ext-diff", "--unified=0", rev, "--", name)
	cmd.Dir = pkg
	b, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git diff: %s", b)
	}
	lines := map[int]bool{}
	for _, m := range hunk.FindAllSubmatch(b, -1) {
		start, _ := strconv.Atoi(string(m[1]))
		count := 1
		if len(m[2]) > 0 {
			count, _ = strconv.Atoi(string(m[2]))
		}
		for i := range count {
			lines[start+i] = true
		}
	}
	return lines, nil
}

func (o options) selectMutations(all []mutation) ([]mutation, error) {
	wanted := map[string]bool{}
	for _, s := range o.only {
		wanted[s] = true
	}
	if o.gapsOf != "" {
		b, err := os.ReadFile(filepath.Join(o.gapsOf, "results.json"))
		if err != nil {
			return nil, refuse("Pass --gaps-of the output directory of a completed check, which holds its results.json.", "--gaps-of %s has no readable results.json", o.gapsOf)
		}
		var prev report
		if err := json.Unmarshal(b, &prev); err != nil || prev.Results == nil {
			return nil, refuse("Pass --gaps-of the output directory of a check that completed, not one that was refused or stopped.", "--gaps-of %s holds no completed check's results", o.gapsOf)
		}
		if prev.Package != o.pkg {
			return nil, refuse("Pass --gaps-of the output directory of a check of this --package.", "--gaps-of %s is a check of %s, not of %s", o.gapsOf, prev.Package, o.pkg)
		}
		for _, m := range prev.Results {
			if m.gap() {
				wanted[m.Key] = true
			}
		}
	}
	diff := map[string]map[int]bool{}
	if o.diffBase != "" {
		cmd := exec.Command("git", "rev-parse", "--verify", "--end-of-options", o.diffBase+"^{commit}")
		cmd.Dir = o.pkg
		b, err := cmd.Output()
		if err != nil {
			return nil, refuse("Pass --diff-base a commit, branch, or tag of the package's git repository, such as HEAD.", "--diff-base %q names no commit of the git repository that holds the package", o.diffBase)
		}
		for _, name := range o.sources {
			lines, err := changedLines(o.pkg, strings.TrimSpace(string(b)), name)
			if err != nil {
				return nil, err
			}
			diff[name] = lines
		}
	}
	var selected []mutation
	for _, m := range all {
		if len(o.only) > 0 || o.gapsOf != "" {
			if !wanted[m.ID] && !wanted[m.Key] {
				continue
			}
			delete(wanted, m.Key)
			delete(wanted, m.ID)
		}
		if lines := diff[m.File]; lines != nil {
			hit := false
			for n := m.Line; n <= max(m.Line, m.EndLine); n++ {
				if lines[n] {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		selected = append(selected, m)
	}
	for _, id := range o.only {
		if wanted[id] {
			return nil, refuse("Pass --only the ids or keys of a report of this package.", "--only %q names no mutant of this run", id)
		}
	}
	if o.sample > 0 {
		score := func(m mutation) string {
			return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(o.seed, "/", m.Key))))
		}
		sort.SliceStable(selected, func(i, j int) bool { return score(selected[i]) < score(selected[j]) })
		count := map[string]int{}
		selected = slices.DeleteFunc(selected, func(m mutation) bool { count[m.File]++; return count[m.File] > o.sample })
	}
	sort.SliceStable(selected, func(i, j int) bool {
		a, b := selected[i], selected[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.ID < b.ID
	})
	return selected, nil
}
