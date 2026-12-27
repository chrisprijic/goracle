package skills_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/chrisprijic/goracle/internal/upstream"
)

//go:generate go run ../internal/upstream/compileskills

const module = "github.com/chrisprijic/goracle"

// The skills and the docs they link to are exactly what upstream's files and
// passages.txt compile to: no edit by hand, and nothing of upstream missing.
func TestSkillsAreCompiled(t *testing.T) {
	want, err := upstream.CompileSkills(upstream.ForTest(t), read(t, "passages.txt"))
	if err != nil {
		t.Errorf("passages.txt does not fit upstream:\n%v", err)
	}
	for path, text := range want {
		if b, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(path))); err != nil {
			t.Error(err)
		} else if got := string(b); got != text {
			t.Errorf("%s is not the compiled file; run go generate ./skills:\n%s", path, firstDifference(got, text))
		}
	}
	for _, path := range docs(t) {
		path = filepath.ToSlash(filepath.Join("skills", path))
		if _, ok := want[path]; !ok && path != "docs/agent-guide.md" {
			t.Errorf("%s is not one of upstream's files", path)
		}
	}
}

func firstDifference(got, want string) string {
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range min(len(gotLines), len(wantLines)) {
		if gotLines[i] != wantLines[i] {
			return fmt.Sprintf("line %d\n     got %s\ncompiled %s", i+1, gotLines[i], wantLines[i])
		}
	}
	return fmt.Sprintf("%d lines, compiled %d", len(gotLines), len(wantLines))
}

// docs lists every agent-facing Markdown file: the skills, the docs they link
// to, and the guide that points at them.
func docs(t *testing.T) []string {
	t.Helper()
	paths := []string{"../docs/glossary.md", "../docs/guide.md", "../docs/intro.md", "../docs/model-styles.md", "../docs/oracle-checklist.md", "../docs/agent-guide.md"}
	for _, root := range []string{".", "../docs/instruments"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
				paths = append(paths, filepath.ToSlash(path))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type block struct{ info, code string }

// split separates prose lines from fenced code blocks.
func split(doc string) (prose []string, blocks []block) {
	var cur *block
	for _, line := range strings.Split(doc, "\n") {
		fence := strings.TrimSpace(line)
		switch {
		case cur == nil && strings.HasPrefix(fence, "```"):
			cur = &block{info: strings.TrimPrefix(fence, "```")}
		case cur != nil && fence == "```":
			blocks = append(blocks, *cur)
			cur = nil
		case cur != nil:
			cur.code += strings.TrimPrefix(line, strings.Repeat(" ", indent(line))) + "\n"
		default:
			prose = append(prose, line)
		}
	}
	return prose, blocks
}

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

func TestSkillFrontmatter(t *testing.T) {
	paths, _ := filepath.Glob("*/SKILL.md")
	if len(paths) != 7 {
		t.Fatalf("want 7 skills, found %v", paths)
	}
	name := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	for _, p := range paths {
		doc := read(t, p)
		head, ok := strings.CutPrefix(doc, "---\n")
		head, _, closed := strings.Cut(head, "\n---\n")
		if !ok || !closed {
			t.Fatalf("%s: no frontmatter", p)
		}
		fields := map[string]string{}
		for _, line := range strings.Split(head, "\n") {
			k, v, _ := strings.Cut(line, ": ")
			fields[k] = strings.Trim(v, `'"`)
		}
		if fields["name"] != filepath.Dir(p) || !name.MatchString(fields["name"]) || len(fields["name"]) > 64 {
			t.Errorf("%s: name %q must match its directory and be lowercase words joined by hyphens", p, fields["name"])
		}
		if d := fields["description"]; d == "" || len(d) > 1024 || strings.ContainsAny(d, "<>") {
			t.Errorf("%s: description must be 1-1024 characters without angle brackets", p)
		}
	}
}

var link = regexp.MustCompile(`\]\(([^)\s]+)\)`)

func TestLinksResolve(t *testing.T) {
	for _, path := range docs(t) {
		prose, _ := split(read(t, path))
		for _, m := range link.FindAllStringSubmatch(strings.Join(prose, "\n"), -1) {
			target := m[1]
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			file, anchor, _ := strings.Cut(target, "#")
			if file == "" {
				file = path
			} else {
				file = filepath.Join(filepath.Dir(path), file)
			}
			info, err := os.Stat(file)
			if err != nil {
				t.Errorf("%s: link %s: %v", path, target, err)
				continue
			}
			if anchor != "" && (info.IsDir() || !slices.Contains(anchors(t, file), anchor)) {
				t.Errorf("%s: link %s: no heading #%s in %s", path, target, anchor, file)
			}
		}
	}
}

// anchors derives GitHub's heading anchors.
func anchors(t *testing.T, path string) []string {
	prose, _ := split(read(t, path))
	var out []string
	for _, line := range prose {
		text, ok := strings.CutPrefix(strings.TrimLeft(line, "#"), " ")
		if !ok || !strings.HasPrefix(line, "#") {
			continue
		}
		var b strings.Builder
		for _, r := range strings.ToLower(text) {
			switch {
			case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
				b.WriteRune(r)
			case r == ' ':
				b.WriteRune('-')
			}
		}
		out = append(out, b.String())
	}
	return out
}

// TestCommandsExist keeps the skills honest about the CLI: every command
// path they run exists, and every --flag they name is one goracle gaps
// accepts, or its watch or stop when the code runs one. The skills write
// goracle gaps flags with two dashes and all other flags with one.
func TestCommandsExist(t *testing.T) {
	accepted := map[string]map[string]bool{}
	for _, name := range []string{"", "watch", "stop"} {
		args := append([]string{"run", "../cmd/goracle", "gaps"}, strings.Fields(name+" -h")...)
		help, _ := exec.Command("go", args...).CombinedOutput()
		accepted[name] = map[string]bool{}
		for _, m := range regexp.MustCompile(`(?m)^\s+-([a-z][a-z-]*)`).FindAllStringSubmatch(string(help), -1) {
			accepted[name][m[1]] = true
		}
		if len(accepted[name]) == 0 {
			t.Fatalf("goracle gaps %s -h listed no flags:\n%s", name, help)
		}
	}
	// A flag belongs to goracle gaps when its code span or code line runs
	// goracle gaps, or when the span is the bare flag (`--only <id>`).
	span := regexp.MustCompile("`[^`\n]+`")
	subcommand := regexp.MustCompile(`goracle gaps (watch|stop)\b`)
	flagRef := regexp.MustCompile(`(?:^|\s)--([a-z][a-z-]*)`)
	cmdRef := regexp.MustCompile(regexp.QuoteMeta(module) + `/((?:cmd|skills)/[a-z-]+)`)
	for _, path := range docs(t) {
		doc := read(t, path)
		prose, blocks := split(doc)
		code := span.FindAllString(strings.Join(prose, "\n"), -1)
		for _, b := range blocks {
			code = append(code, strings.Split(b.code, "\n")...)
		}
		for _, c := range code {
			c = strings.Trim(c, "`")
			if !strings.Contains(c, "goracle gaps") && !strings.HasPrefix(c, "--") {
				continue
			}
			name := ""
			if m := subcommand.FindStringSubmatch(c); m != nil {
				name = m[1]
			}
			for _, m := range flagRef.FindAllStringSubmatch(c, -1) {
				if !accepted[name][m[1]] {
					t.Errorf("%s: goracle gaps %s has no --%s flag (in %q)", path, name, m[1], c)
				}
			}
		}
		for _, m := range cmdRef.FindAllStringSubmatch(doc, -1) {
			if _, err := os.Stat(filepath.Join("..", m[1], "main.go")); err != nil {
				t.Errorf("%s: %s/%s is not a command in this module", path, module, m[1])
			}
		}
	}
}

// TestGoBlocks type-checks every Go block that declares something, in a
// scratch module that requires this one, and runs the allowed-outcome check
// on a trace with no notices. The other blocks show calls and their results.
func TestGoBlocks(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", fmt.Sprintf("module example.com/skills\n\ngo 1.26.0\n\nrequire %s v0.0.0\n\nreplace %s => %s\n", module, module, root))
	snippetImports := []string{"errors", "fmt", "maps", "math", "reflect", "slices", "strings", "time", module}
	for i, path := range docs(t) {
		_, blocks := split(read(t, path))
		var snippets strings.Builder
		for _, b := range blocks {
			if b.info == "go" && declares.MatchString(b.code) {
				snippets.WriteString(b.code + "\n")
			}
		}
		if snippets.Len() == 0 {
			continue
		}
		var src strings.Builder
		fmt.Fprintf(&src, "// Go blocks from %s.\npackage snippets\n\nimport (\n", path)
		for _, imp := range snippetImports {
			fmt.Fprintf(&src, "\t%q\n", imp)
		}
		src.WriteString(")\n\nvar _, _, _, _, _, _, _ = errors.New, fmt.Sprint, math.Abs, reflect.DeepEqual, strings.Cut, time.Now, goracle.Exact[int]\nvar _, _ = maps.Clone(map[int]int{}), slices.Clone([]int{})\n\n")
		src.WriteString(snippets.String())
		write(fmt.Sprintf("snippets/doc%d/snippets.go", i), src.String())
		if path == "../docs/model-styles.md" {
			write(fmt.Sprintf("snippets/doc%d/snippets_test.go", i), "package snippets\n\nimport \"testing\"\n\nfunc TestNoNotices(t *testing.T) {\n\tif noticesCheck(struct{}{}, nil, struct{}{}) == nil {\n\t\tt.Error(\"noticesCheck passed a trace with no notices\")\n\t}\n}\n")
		}
	}
	goCmd(t, dir, "mod", "tidy")
	goCmd(t, dir, "vet", "./...")
	goCmd(t, dir, "test", "-count=1", "./...")
}

var declares = regexp.MustCompile(`(?m)^(func|type|var|const) `)

func goCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
