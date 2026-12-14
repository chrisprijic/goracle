package install

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"text/template"
)

//go:embed agents-block.md
var blockTemplate string

const (
	beginMarker = "<!-- BEGIN goracle"
	endMarker   = "<!-- END goracle -->"
)

type options struct {
	module, repo, into, instructions string
	oracleFiles, gapCheck, lint      string
	dryRun                           bool
}

type skill struct{ name, description string }

type write struct{ path, content string }

func Run(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("goracle init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	o := options{module: modulePath()}
	flags.StringVar(&o.repo, "repo", ".", "directory of the Go module that requires "+o.module)
	flags.StringVar(&o.into, "into", ".claude/skills,.agents/skills", "comma-separated skills directories, relative to -repo or absolute; empty writes no pointers")
	flags.StringVar(&o.instructions, "instructions", "", "instruction file relative to -repo (default AGENTS.md, or CLAUDE.md when only it exists); \"none\" skips the block")
	flags.StringVar(&o.oracleFiles, "oracle-files", "*_oracle_test.go", "oracle file glob for the instruction block")
	flags.StringVar(&o.gapCheck, "gap-check", "", "gap check command for the instruction block")
	flags.StringVar(&o.lint, "lint", "", "lint command for the instruction block")
	flags.BoolVar(&o.dryRun, "dry-run", false, "print the planned writes and change nothing")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if err := install(o, out); err != nil {
		fmt.Fprintln(stderr, "goracle init:", err)
		return 2
	}
	return 0
}

// modulePath derives the goracle module from this command's own package path,
// so a renamed module needs no edit here.
func modulePath() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		if m, ok := strings.CutSuffix(info.Path, "/cmd/goracle"); ok {
			return m
		}
	}
	return "github.com/chrisprijic/goracle"
}

func install(o options, out io.Writer) error {
	dir, err := moduleDir(o.repo, o.module)
	if err != nil {
		return err
	}
	skills, err := readSkills(filepath.Join(dir, "skills"))
	if err != nil {
		return err
	}
	var writes []write
	var conflicts []string
	for _, into := range splitList(o.into) {
		base, err := resolve(o.repo, into)
		if err != nil {
			return err
		}
		for _, s := range skills {
			w := write{filepath.Join(base, s.name, "SKILL.md"), pointer(o.module, s)}
			if old, err := os.ReadFile(w.path); err == nil && !strings.Contains(string(old), generatedBy(o.module)) {
				conflicts = append(conflicts, w.path)
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			writes = append(writes, w)
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("refusing to overwrite skills this command did not write:\n  %s\nremove them or choose another -into", strings.Join(conflicts, "\n  "))
	}
	if o.instructions != "none" {
		w, err := instructionWrite(o)
		if err != nil {
			return err
		}
		writes = append(writes, w)
		for _, p := range []string{"<lint command>", "<gap check command>", "<oracle file glob>"} {
			if strings.Contains(w.content, p) {
				fmt.Fprintf(out, "placeholder %s left in %s\n", p, w.path)
			}
		}
	}
	for _, w := range writes {
		if err := apply(w, o.dryRun, out); err != nil {
			return err
		}
	}
	for _, into := range splitList(o.into) {
		if ignored(o.repo, into) {
			fmt.Fprintf(out, "warning: git ignores %s; commit the pointers elsewhere or add a .gitignore exception\n", into)
		}
	}
	return nil
}

func moduleDir(repo, module string) (string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module)
	cmd.Dir = repo
	b, err := cmd.CombinedOutput()
	dir := strings.TrimSpace(string(b))
	switch {
	case err != nil:
		return "", fmt.Errorf("%s does not require %s: %s", repo, module, dir)
	case dir == "":
		return "", fmt.Errorf("%s is not downloaded; run go mod download %s", module, module)
	}
	return dir, nil
}

// readSkills finds every skill directory, so a new skill needs no edit here.
func readSkills(root string) ([]skill, error) {
	paths, err := filepath.Glob(filepath.Join(root, "*", "SKILL.md"))
	if err != nil || len(paths) == 0 {
		return nil, fmt.Errorf("no skills under %s", root)
	}
	var skills []skill
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		s, err := frontmatter(string(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		skills = append(skills, s)
	}
	return skills, nil
}

// frontmatter keeps the description's raw YAML text, quotes included, so the
// pointer matches the same requests as the skill it names.
func frontmatter(doc string) (skill, error) {
	head, ok := strings.CutPrefix(doc, "---\n")
	head, _, closed := strings.Cut(head, "\n---\n")
	if !ok || !closed {
		return skill{}, errors.New("missing frontmatter")
	}
	var s skill
	for _, line := range strings.Split(head, "\n") {
		if v, ok := strings.CutPrefix(line, "name: "); ok {
			s.name = v
		} else if v, ok := strings.CutPrefix(line, "description: "); ok {
			s.description = v
		}
	}
	if s.name == "" || s.description == "" {
		return skill{}, errors.New("frontmatter needs name and description")
	}
	return s, nil
}

func generatedBy(module string) string { return "Generated by " + module + "/cmd/goracle init." }

func pointer(module string, s skill) string {
	return fmt.Sprintf(`---
name: %s
description: %s
---

<!-- %s Rerun it to update; edits here are overwritten. -->

Read the installed copy of this skill in full, and follow it. From the Go
module you are working in, find the goracle module:

`+"```sh\ngo list -m -f '{{.Dir}}' %s\n```"+`

The skill is `+"`<that directory>/skills/%s/SKILL.md`"+`. If the command prints
nothing, run `+"`go mod download %s`"+` and look again. If it fails because the
module is not required there, say so and stop.
`, s.name, s.description, generatedBy(module), module, s.name, module)
}

func instructionWrite(o options) (write, error) {
	name := o.instructions
	if name == "" {
		name = "AGENTS.md"
		if !exists(filepath.Join(o.repo, name)) && exists(filepath.Join(o.repo, "CLAUDE.md")) {
			name = "CLAUDE.md"
		}
	}
	path := filepath.Join(o.repo, name)
	block, err := renderBlock(o)
	if err != nil {
		return write{}, err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return write{}, err
	}
	text := string(old)
	start := strings.Index(text, beginMarker)
	end := strings.Index(text, endMarker)
	switch {
	case start < 0 && end < 0:
		if text != "" {
			text = strings.TrimRight(text, "\n") + "\n\n"
		}
		return write{path, text + block}, nil
	case start < 0 || end < start:
		return write{}, fmt.Errorf("%s has an unmatched goracle marker; fix it by hand", path)
	}
	return write{path, text[:start] + strings.TrimSuffix(block, "\n") + text[end+len(endMarker):]}, nil
}

func renderBlock(o options) (string, error) {
	t, err := template.New("block").Delims("[[", "]]").Parse(blockTemplate)
	if err != nil {
		return "", err
	}
	or := func(v, placeholder string) string {
		if v == "" {
			return placeholder
		}
		return v
	}
	var b strings.Builder
	err = t.Execute(&b, map[string]string{
		"Module":      o.module,
		"OracleFiles": or(o.oracleFiles, "<oracle file glob>"),
		"GapCheck":    or(o.gapCheck, "<gap check command>"),
		"Lint":        or(o.lint, "<lint command>"),
	})
	return b.String(), err
}

func apply(w write, dryRun bool, out io.Writer) error {
	if old, err := os.ReadFile(w.path); err == nil && string(old) == w.content {
		fmt.Fprintln(out, "unchanged", w.path)
		return nil
	}
	if dryRun {
		fmt.Fprintln(out, "would write", w.path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(w.path, []byte(w.content), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(out, "wrote", w.path)
	return nil
}

func resolve(repo, dir string) (string, error) {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, rest), nil
	}
	if filepath.IsAbs(dir) {
		return dir, nil
	}
	return filepath.Join(repo, dir), nil
}

// ignored reports a directory git would leave out of a commit. Outside a git
// repository it reports false.
func ignored(repo, dir string) bool {
	if filepath.IsAbs(dir) || strings.HasPrefix(dir, "~/") {
		return false
	}
	cmd := exec.Command("git", "check-ignore", "-q", dir)
	cmd.Dir = repo
	return cmd.Run() == nil
}

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
