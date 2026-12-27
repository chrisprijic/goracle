package gen_test

import (
	"go/ast"
	"go/parser"
	"go/token"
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

// Each function of the package has one row in the catalogue and an example that
// go doc shows with it, and the catalogue names only what exists.
func TestCatalogueListsEveryGenerator(t *testing.T) {
	page := readFile(t, "../docs/catalogue.md")
	rows, functions := map[string]int{}, map[string]bool{}
	for _, m := range regexp.MustCompile("(?m)^\\| `gen\\.(\\w+)").FindAllStringSubmatch(page, -1) {
		rows[m[1]]++
	}
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	examples := ""
	for _, p := range sources {
		text := readFile(t, p)
		if strings.HasSuffix(p, "_test.go") {
			examples += text
			continue
		}
		for _, m := range regexp.MustCompile(`(?m)^func ([A-Z]\w*)`).FindAllStringSubmatch(text, -1) {
			functions[m[1]] = true
		}
	}
	for name := range functions {
		if rows[name] != 1 {
			t.Errorf("docs/catalogue.md has %d rows for gen.%s", rows[name], name)
		}
		if !strings.Contains(examples, "\nfunc Example"+name+"() {") {
			t.Errorf("gen.%s has no example", name)
		}
	}
	names := exported(t, ".")
	for _, m := range regexp.MustCompile(`\bgen\.([A-Z]\w*)`).FindAllStringSubmatch(page, -1) {
		if !names[m[1]] {
			t.Errorf("docs/catalogue.md names gen.%s, which does not exist", m[1])
		}
	}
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
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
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
