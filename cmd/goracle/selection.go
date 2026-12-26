package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/internal/tool"
)

type mutation struct {
	ID          string            `json:"id"`
	Key         string            `json:"key"`
	File        string            `json:"source"`
	Function    string            `json:"function"`
	Line        int               `json:"line"`
	EndLine     int               `json:"endLine"`
	Column      int               `json:"column"`
	Operator    string            `json:"operator"`
	Original    string            `json:"original"`
	Replacement string            `json:"replacement"`
	Author      string            `json:"author,omitempty"`
	Intent      string            `json:"intent,omitempty"`
	Evidence    string            `json:"evidence,omitempty"`
	Outside     string            `json:"outside,omitempty"`
	patch       []byte            // an authored mutant's source file, patched
	overlay     map[string][]byte // an authored mutant's build overlay
	// foreign says an authored mutant's edit imports a package that the
	// package does not, whose files the store's fingerprint may not cover.
	foreign bool
}

func (m mutation) authored() bool { return m.Operator == "authored" }

func readAuthored(dir string, files map[string][]byte) ([]mutation, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, refuse("Pass --mutants the directory that holds the authored mutants' JSON files.", "--mutants %s is not a directory", dir)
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
			m := mutation{ID: "authored:" + d.ID, Key: d.Source + "#authored:" + d.ID, File: d.Source, Operator: "authored", Author: d.Author, Intent: d.Intent, Original: d.Find, Replacement: d.Replace}
			i := bytes.Index(src, []byte(d.Find))
			if i >= 0 && !bytes.Contains(src[i+1:], []byte(d.Find)) {
				m.patch = bytes.Replace(src, []byte(d.Find), []byte(d.Replace), 1)
				m.Line = bytes.Count(src[:i], []byte("\n")) + 1
				m.Column = i - bytes.LastIndexByte(src[:i], '\n')
				m.EndLine = m.Line + strings.Count(d.Find, "\n")
				// The edit is where the two texts first differ.
				same := 0
				for same < min(len(d.Find)-1, len(d.Replace)) && d.Find[same] == d.Replace[same] {
					same++
				}
				m.Function = symbolAt(d.Source, src, i+same)
				if m.Function == "" {
					// An insertion after "5 " in "5 // why" still changes the 5.
					m.Function = symbolAt(d.Source, src, len(bytes.TrimRight(src[:i+same], " \t")))
				}
			}
			changes = append(changes, m)
		}
	}
	return changes, nil
}

const authoredFix = "Give each authored mutant a unique id, source, find, replace, intent and author, " + help + "."

// symbolAt names the function or the package-level variable or constant
// that the byte at offset is in or right after, or "" for none. Text
// inserted at the end of a declaration changes that declaration.
func symbolAt(name string, src []byte, offset int) string {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, name, src, parser.SkipObjectResolution)
	if err != nil {
		return ""
	}
	pos := fs.File(file.Pos()).Pos(offset)
	for _, d := range file.Decls {
		if pos < d.Pos() || pos > d.End() {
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
				v, ok := spec.(*ast.ValueSpec)
				if !ok || pos > v.End() || pos < v.Pos() && gd.Lparen.IsValid() {
					continue
				}
				for i, value := range v.Values {
					if pos >= value.Pos() && pos <= value.End() {
						return ownership.Initialized(gd, v, i)
					}
				}
				return ownership.Initialized(gd, v, 0)
			}
		}
	}
	return ""
}

var hunk = regexp.MustCompile(`(?m)^@@ -[0-9]+(?:,[0-9]+)? \+([0-9]+)(?:,([0-9]+))? @@`)

// changedLines returns the lines of the source file name that changed since
// commit: every line of a file that git does not track, since git diff
// leaves such a file out, and otherwise each line the diff adds or changes.
// Paths are literal, so a name with * or : names one file (check.mjs:3920-3960).
func changedLines(ctx context.Context, pkg, commit, name string) (map[int]bool, error) {
	git := func(args ...string) ([]byte, error) {
		cmd := tool.Command(ctx, pkg, "git", append([]string{"--literal-pathspecs"}, args...)...)
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s failed: %s", strings.Join(args, " "), stderrOf(err))
		}
		return b, nil
	}
	lines := map[int]bool{}
	tracked, err := git("ls-files", "-z", "--", name)
	if err != nil {
		return nil, err
	}
	if len(tracked) == 0 {
		src, err := os.ReadFile(filepath.Join(pkg, name))
		if err != nil {
			return nil, err
		}
		for n := range bytes.Count(src, []byte("\n")) + 1 {
			lines[n+1] = true
		}
		return lines, nil
	}
	// A repository's diff.interHunkContext would join two near hunks across
	// the unchanged lines between them, which -U0 alone does not undo.
	diff, err := git("diff", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "-U0", "--inter-hunk-context=0", commit, "--", name)
	if err != nil {
		return nil, err
	}
	for _, m := range hunk.FindAllSubmatch(diff, -1) {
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

// selectMutations returns the mutants this run judges, as upstream's
// keyAndSelect and its --diff-base filter choose them (report.mjs:76-101,
// check.mjs:2934-3023). --only and --gaps-of name mutants by id or key.
// --sample then keeps a fixed count of each source's operator mutants.
// --diff-base then keeps the mutants on changed lines, and an authored
// mutant that does not apply, which every run reports.
func (r *runner) selectMutations(all []mutation) ([]mutation, error) {
	only := slices.Clone(r.only)
	var prev report
	if r.gapsOf != "" {
		b, err := os.ReadFile(filepath.Join(r.gapsOf, "results.json"))
		if err != nil {
			return nil, refuse("Pass --gaps-of the output directory of a completed check, which holds its results.json.", "--gaps-of %s has no readable results.json", r.gapsOf)
		}
		if err := json.Unmarshal(b, &prev); err != nil || prev.Results == nil {
			return nil, refuse("Pass --gaps-of the output directory of a check that completed, not one that was refused or stopped.", "--gaps-of %s holds no completed check's results", r.gapsOf)
		}
		if theirs, err := filepath.EvalSymlinks(prev.Options.Pkg); err != nil || theirs != r.pkg {
			return nil, refuse("Pass --gaps-of the output directory of a check of this --package.", "--gaps-of %s is a check of %s, not of %s", r.gapsOf, prev.Options.Pkg, r.pkg)
		}
		// Such a check judged no mutant, so it has no gaps to run again
		// (args.mjs lines 195 to 201).
		if prev.Options.NoMutants {
			return nil, refuse("Pass --gaps-of the output directory of a check that judged mutants, a run without --no-mutants.", "--gaps-of %s is a check with --no-mutants, which judged no mutant", r.gapsOf)
		}
	}
	// With --no-mutants an option that selects mutants selects nothing, and
	// the summary says so (check.mjs lines 3100 to 3107 and 3185 to 3190).
	if r.noMutants {
		r.judgedOnly = "--no-mutants: the oracles run once, and no mutant tests their coverage"
		r.say("note", "%s", r.judgedOnly)
		return nil, nil
	}
	if r.gapsOf != "" {
		gaps := 0
		for _, m := range prev.Results {
			if m.gap() {
				only = append(only, m.Key)
				gaps++
			}
		}
		r.say("note", "--gaps-of %s: that check reported %d gaps, and this run selects them by their keys", r.gapsOf, gaps)
		// The report's options name them, as upstream's only does, in a list
		// that is there when it is empty.
		r.only = append([]string{}, only...)
	}
	byName := len(only) > 0 || r.gapsOf != ""
	requested, found := map[string]bool{}, map[string]bool{}
	for _, name := range only {
		requested[name] = true
	}
	var operators, authored []mutation
	for _, m := range all {
		switch {
		case byName && !requested[m.ID] && !requested[m.Key]:
			continue
		case m.authored():
			authored = append(authored, m)
		default:
			operators = append(operators, m)
		}
		found[m.ID], found[m.Key] = true, true
	}
	var unknown []string
	for _, name := range only {
		if !found[name] {
			unknown = append(unknown, name)
			found[name] = true
		}
	}
	if n := len(unknown); n > 0 {
		more := ""
		if n > 10 {
			unknown, more = unknown[:10], fmt.Sprintf(", and %d more", n-10)
		}
		r.say("note", "%d of the selected names are no mutant of this run, so it does not judge them: %s%s", n, strings.Join(unknown, ", "), more)
	}
	if r.sample > 0 {
		// A fixed-seed shuffle of each source's mutants, so a survey samples
		// the same mutants every run, whatever --seed is. The draws are
		// upstream's, computed in float64 as JavaScript computes them.
		seed := 20251102.0
		random := func() float64 {
			seed = math.Mod(float64(seed*1103515245)+12345, 1<<31)
			return seed / (1 << 31)
		}
		var sampled []mutation
		for _, name := range r.sources {
			var own []mutation
			for _, m := range operators {
				if m.File == name {
					own = append(own, m)
				}
			}
			for i := len(own) - 1; i > 0; i-- {
				j := int(random() * float64(i+1))
				own[i], own[j] = own[j], own[i]
			}
			sampled = append(sampled, own[:min(len(own), r.sample)]...)
		}
		operators = sampled
	}
	selected := append(operators, authored...)
	if r.diffBase != "" {
		cmd := tool.Command(r.ctx, r.pkg, "git", "rev-parse", "--verify", "--end-of-options", r.diffBase+"^{commit}")
		b, err := cmd.Output()
		if err != nil {
			return nil, refuse("Pass --diff-base a commit, branch, or tag of the package's git repository, such as HEAD.", "--diff-base %q names no commit of the git repository that holds the package", r.diffBase)
		}
		r.diffCommit = strings.TrimSpace(string(b))
		diff := map[string]map[int]bool{}
		for _, name := range r.sources {
			if diff[name], err = changedLines(r.ctx, r.pkg, r.diffCommit, name); err != nil {
				return nil, err
			}
		}
		total := len(selected)
		selected = slices.DeleteFunc(selected, func(m mutation) bool {
			if m.authored() && m.patch == nil {
				return false
			}
			for n := m.Line; n <= max(m.Line, m.EndLine); n++ {
				if diff[m.File][n] {
					return false
				}
			}
			return true
		})
		judged := len(selected)
		for _, m := range selected {
			if m.authored() && m.patch == nil {
				judged--
			}
		}
		r.judgedOnly = fmt.Sprintf("--diff-base %s: %d of %d mutants are on changed lines; the others are not judged in this run", r.diffBase, judged, total)
		r.say("note", "%s", r.judgedOnly)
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
