package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const module = "github.com/chrisprijic/goracle"

// consumer makes a throwaway module that requires the goracle module through
// a replace directive, the way an adopting repository does.
func consumer(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gomod := "module example.com/consumer\n\ngo 1.26.0\n\nrequire " + module + " v0.0.0\n\nreplace " + module + " => " + root + "\n"
	writeFile(t, filepath.Join(dir, "go.mod"), gomod)
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func run(t *testing.T, o options) string {
	t.Helper()
	var out strings.Builder
	if err := install(o, &out); err != nil {
		t.Fatalf("install: %v\n%s", err, out.String())
	}
	return out.String()
}

func defaults(repo string) options {
	return options{module: module, repo: repo, into: ".claude/skills,.agents/skills"}
}

// A vendored module answers go list -m with no directory unless -mod=readonly.
func TestPointersResolveToInstalledSkills(t *testing.T) {
	repo := consumer(t)
	vendor := exec.Command("go", "mod", "vendor")
	vendor.Dir = repo
	if out, err := vendor.CombinedOutput(); err != nil {
		t.Fatalf("go mod vendor: %v\n%s", err, out)
	}
	run(t, defaults(repo))
	sources, err := readSkills("..")
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 7 {
		t.Fatalf("want 7 skills, found %d", len(sources))
	}
	lookup := regexp.MustCompile(`(?m)^go list -mod=readonly -m -f '\{\{\.Dir\}\}' (\S+)$`)
	for _, into := range []string{".claude/skills", ".agents/skills"} {
		for _, src := range sources {
			text := readFile(t, filepath.Join(repo, into, src.name, "SKILL.md"))
			got, err := frontmatter(text)
			if err != nil || got != src {
				t.Fatalf("%s/%s: frontmatter %+v, want %+v (%v)", into, src.name, got, src, err)
			}
			m := lookup.FindStringSubmatch(text)
			if m == nil {
				t.Fatalf("%s/%s has no lookup command:\n%s", into, src.name, text)
			}
			cmd := exec.Command("go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", m[1])
			cmd.Dir = repo
			dir, err := cmd.Output()
			if err != nil {
				t.Fatalf("pointer lookup failed: %v", err)
			}
			target := filepath.Join(strings.TrimSpace(string(dir)), "skills", src.name, "SKILL.md")
			if !strings.Contains(text, "skills/"+src.name+"/SKILL.md") || !exists(target) {
				t.Fatalf("%s/%s does not lead to %s", into, src.name, target)
			}
		}
	}
}

// The file has CRLF line ends, as git checks it out on some Windows machines.
func TestInstructionBlockIsAddedThenReplaced(t *testing.T) {
	repo := consumer(t)
	writeFile(t, filepath.Join(repo, "AGENTS.md"), "# Agents\r\n\r\nKeep this line.\r\n")
	out := run(t, defaults(repo))
	if !strings.Contains(out, "placeholder <gap check command>") || !strings.Contains(out, "placeholder <lint command>") {
		t.Fatalf("unfilled placeholders not reported:\n%s", out)
	}
	o := defaults(repo)
	o.gapCheck = "go run github.com/chrisprijic/goracle/cmd/goracle gaps --source a.go"
	o.lint = "go vet ./..."
	o.oracleFiles = "a_oracle_test.go"
	if out := run(t, o); strings.Contains(out, "placeholder") {
		t.Fatalf("filled placeholders still reported:\n%s", out)
	}
	// A run without the flags keeps the values the block holds.
	if out := run(t, defaults(repo)); strings.Contains(out, "wrote") {
		t.Fatalf("a run without flags changed files:\n%s", out)
	}
	text := readFile(t, filepath.Join(repo, "AGENTS.md"))
	if strings.Count(text, beginMarker) != 1 || strings.Count(text, endMarker) != 1 {
		t.Fatalf("want exactly one block:\n%s", text)
	}
	for _, want := range []string{"Keep this line.", "**Who owns what.**", "skills/goracle-explain/SKILL.md", o.gapCheck, "`go vet ./...`", "`a_oracle_test.go`", "go list -mod=readonly -m -f '{{.Dir}}' " + module} {
		if !strings.Contains(text, want) {
			t.Fatalf("AGENTS.md lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "\n") != strings.Count(text, "\r\n") {
		t.Fatalf("mixed line ends:\n%q", text)
	}
}

// A block of an earlier template keeps its values when an upgrade replaces it.
func TestUpgradeKeepsOlderBlockValues(t *testing.T) {
	repo := consumer(t)
	writeFile(t, filepath.Join(repo, "AGENTS.md"), beginMarker+" (template 3) -->\n\nLint each package with an oracle file or changed owned code after you edit\nit: `make lint`. Fix every report. Never silence a rule.\n\nOracle files: `*_law_test.go`. Gap check: `make gaps`.\n\n"+endMarker+"\n")
	run(t, defaults(repo))
	text := readFile(t, filepath.Join(repo, "AGENTS.md"))
	for _, want := range []string{"`make lint`. Fix", "Oracle files: `*_law_test.go`. Gap check: `make gaps`."} {
		if !strings.Contains(text, want) {
			t.Fatalf("AGENTS.md lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "template 3") {
		t.Fatalf("the older block is still there:\n%s", text)
	}
}

func TestPrefersExistingClaudeFile(t *testing.T) {
	repo := consumer(t)
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), "# Claude\n")
	o := defaults(repo)
	o.into = ""
	run(t, o)
	if exists(filepath.Join(repo, "AGENTS.md")) || !strings.Contains(readFile(t, filepath.Join(repo, "CLAUDE.md")), beginMarker) {
		t.Fatal("the block did not go into the existing CLAUDE.md")
	}
}

func TestRefusesForeignSkillAndWritesNothing(t *testing.T) {
	repo := consumer(t)
	foreign := filepath.Join(repo, ".agents/skills/goracle-design/SKILL.md")
	writeFile(t, foreign, "---\nname: goracle-design\ndescription: mine\n---\n")
	var out strings.Builder
	err := install(defaults(repo), &out)
	if err == nil || !strings.Contains(err.Error(), foreign) {
		t.Fatalf("want a refusal naming %s, got %v", foreign, err)
	}
	if readFile(t, foreign) != "---\nname: goracle-design\ndescription: mine\n---\n" || exists(filepath.Join(repo, ".claude")) || exists(filepath.Join(repo, "AGENTS.md")) {
		t.Fatal("a refused run changed files")
	}
}

func TestRejectsUnmatchedMarker(t *testing.T) {
	repo := consumer(t)
	writeFile(t, filepath.Join(repo, "AGENTS.md"), beginMarker+" (template 1) -->\nhalf a block\n")
	o := defaults(repo)
	o.into = ""
	if err := install(o, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "unmatched") {
		t.Fatalf("want an unmatched-marker refusal, got %v", err)
	}
}

func TestDryRunAndGlobalPointers(t *testing.T) {
	repo := consumer(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir reads it on Windows
	o := defaults(repo)
	o.into, o.instructions, o.dryRun = "~/.claude/skills", "none", true
	if out := run(t, o); !strings.Contains(out, "would write "+filepath.Join(home, ".claude/skills")) {
		t.Fatalf("dry run did not plan the home pointers:\n%s", out)
	}
	if exists(filepath.Join(home, ".claude")) || exists(filepath.Join(repo, "AGENTS.md")) {
		t.Fatal("a dry run wrote files")
	}
	o.dryRun = false
	run(t, o)
	if !exists(filepath.Join(home, ".claude/skills/goracle-setup/SKILL.md")) {
		t.Fatal("no global pointer written")
	}
}

func TestRefusesModuleThatDoesNotRequireOracles(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "go.mod"), "module example.com/other\n\ngo 1.26.0\n")
	if err := install(defaults(repo), &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "does not require") {
		t.Fatalf("want a refusal, got %v", err)
	}
}
