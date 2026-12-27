package gen_test

import (
	"go/ast"
	"go/doc"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The fast-check coverage report has one row for each pinned export, with a
// known status, its counts and only Go names that exist. A gap passes.
func TestFastCheckCoverage(t *testing.T) {
	pinned, version := pinnedExports(t)
	page := readFile(t, "../docs/fast-check.md")
	if !strings.Contains(page, "fast-check](https://github.com/dubzzz/fast-check) "+version) {
		t.Errorf("docs/fast-check.md does not name fast-check %s, the pinned version", version)
	}
	head, rest, _ := strings.Cut(page, "\n## Exports\n")
	table, _, _ := strings.Cut(rest, "\n## ")
	counts := map[string]int{}
	rows := map[string]bool{}
	for _, line := range strings.Split(table, "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) != 4 {
			t.Errorf("row %q has %d cells, want 4", line, len(cells))
			continue
		}
		name, status, form, notes := strings.Trim(cells[0], "`"), cells[1], cells[2], cells[3]
		if rows[name] {
			t.Errorf("%s has two rows", name)
		}
		rows[name] = true
		counts[status]++
		switch status {
		case "covered", "equivalent", "gap":
			if form == "" {
				t.Errorf("%s is %s but names no Go form", name, status)
			}
		case "not needed":
			if notes == "" {
				t.Errorf("%s is not needed but gives no reason", name)
			}
		default:
			t.Errorf("%s has the unknown status %q", name, status)
		}
	}
	for _, name := range pinned {
		if !rows[name] {
			t.Errorf("fast-check %s exports %s, which has no row", version, name)
		}
		delete(rows, name)
	}
	for name := range rows {
		t.Errorf("%s has a row but fast-check %s does not export it", name, version)
	}
	stated := map[string]int{}
	for _, m := range regexp.MustCompile(`(?m)^\| (covered|equivalent|gap|not needed|total) \| (\d+) \|$`).FindAllStringSubmatch(head, -1) {
		stated[m[1]], _ = strconv.Atoi(m[2])
	}
	counts["total"] = len(pinned)
	for _, status := range []string{"covered", "equivalent", "gap", "not needed", "total"} {
		if stated[status] != counts[status] {
			t.Errorf("the page counts %d %s, the rows %d", stated[status], status, counts[status])
		}
	}
	names := map[string]map[string]bool{"gen": exported(t, "."), "goracle": exported(t, "..")}
	for _, m := range regexp.MustCompile(`\b(gen|goracle)\.([A-Z]\w*)`).FindAllStringSubmatch(page, -1) {
		if !names[m[1]][m[2]] {
			t.Errorf("the page names %s.%s, which does not exist", m[1], m[2])
		}
	}
}

// The package comment lists each function once, and names only what exists.
// Each function has an example, which needs nothing of another file, so that a
// reader of go doc sees all of it.
func TestPackageCommentListsEveryGenerator(t *testing.T) {
	names, examples := exported(t, "."), map[string]bool{}
	files := parsed(t, ".", true)
	declared := map[string]*ast.File{}
	for _, f := range files {
		for name := range f.Scope.Objects {
			declared[name] = f
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil {
				continue
			}
			of := strings.TrimPrefix(types.ExprString(fn.Recv.List[0].Type), "*")
			of, _, _ = strings.Cut(of, "[")
			if home := declared[of]; home != f && len(doc.Examples(home)) > 0 {
				t.Errorf("an example that uses %s does not show its method %s, which is in another file", of, fn.Name.Name)
			}
		}
	}
	for _, e := range doc.Examples(files...) {
		examples[e.Name] = true
		if e.Play == nil {
			t.Errorf("Example%s needs something of another file", e.Name)
		}
		// A file that is one example is shown whole, whatever it needs.
		if f, ok := e.Code.(*ast.File); ok {
			for _, id := range f.Unresolved {
				if declared[id.Name] != nil {
					t.Errorf("Example%s needs %s of another file", e.Name, id.Name)
				}
			}
		}
		if word, ok := strings.CutPrefix(e.Name, "_"); ok {
			names["Example ("+strings.ToUpper(word[:1])+word[1:]+")"] = true
		}
	}
	listed := map[string]int{}
	entry, link := regexp.MustCompile(`^//   - \[(\w+)\] `), regexp.MustCompile(`\[(\w+)\]|(Example \(\w+\))`)
	for _, line := range strings.Split(readFile(t, "doc.go"), "\n") {
		if strings.HasPrefix(line, "//\t") {
			continue // code
		}
		if m := entry.FindStringSubmatch(line); m != nil {
			listed[m[1]]++
		}
		for _, m := range link.FindAllStringSubmatch(line, -1) {
			if name := m[1] + m[2]; !names[name] {
				t.Errorf("the package comment names %s, which does not exist", name)
			}
		}
	}
	for _, f := range parsed(t, ".", false) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() {
				continue
			}
			name := fn.Name.Name
			if listed[name] != 1 {
				t.Errorf("the package comment lists %s %d times", name, listed[name])
			}
			if !examples[name] {
				t.Errorf("%s has no example", name)
			}
		}
	}
}

// parsed reads the Go files of dir, either its tests or the rest.
func parsed(t *testing.T, dir string, tests bool) (files []*ast.File) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") != tests {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	return files
}

// pinnedExports reads the export names and the version they come from.
func pinnedExports(t *testing.T) (names []string, version string) {
	t.Helper()
	header, body, _ := strings.Cut(readFile(t, "testdata/fast-check-exports.txt"), "\n")
	version = strings.TrimSuffix(strings.Fields(header)[2], ":")
	return strings.Fields(body), version
}

// exported lists the exported top-level names of the package in dir.
func exported(t *testing.T, dir string) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, f := range parsed(t, dir, false) {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					names[d.Name.Name] = d.Name.IsExported()
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						names[s.Name.Name] = s.Name.IsExported()
					case *ast.ValueSpec:
						for _, n := range s.Names {
							names[n.Name] = n.IsExported()
						}
					}
				}
			}
		}
	}
	return names
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
