package install

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
)

const (
	beginMarker = "<!-- BEGIN goracle"
	endMarker   = "<!-- END goracle -->"

	oracleFilesPlaceholder = "<oracle file glob>"
	gapCheckPlaceholder    = "<gap check command>"
	lintPlaceholder        = "<lint command>"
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
	flags.StringVar(&o.oracleFiles, "oracle-files", "", "oracle file glob for the instruction block (default the block's value, or *_oracle_test.go)")
	flags.StringVar(&o.gapCheck, "gap-check", "", "gap check command for the instruction block (default the block's value)")
	flags.StringVar(&o.lint, "lint", "", "lint command for the instruction block (default the block's value)")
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
		w, err := instructionWrite(o, filepath.Join(dir, "skills", "goracle-setup", "SKILL.md"))
		if err != nil {
			return err
		}
		writes = append(writes, w)
		for _, p := range []string{lintPlaceholder, gapCheckPlaceholder} {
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

// moduleDir finds the module in the module cache. -mod=readonly keeps a
// vendored module from answering with no directory.
func moduleDir(repo, module string) (string, error) {
	cmd := exec.Command("go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", module)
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

`+"```sh\ngo list -mod=readonly -m -f '{{.Dir}}' %s\n```"+`

The skill is `+"`<that directory>/skills/%s/SKILL.md`"+`. If the command prints
nothing, run `+"`go mod download %s`"+` and look again. If it fails because the
module is not required there, say so and stop.
`, s.name, s.description, generatedBy(module), module, s.name, module)
}

// instructionWrite takes the block from the setup skill, which shows it whole.
func instructionWrite(o options, setup string) (write, error) {
	name := o.instructions
	if name == "" {
		name = "AGENTS.md"
		if !exists(filepath.Join(o.repo, name)) && exists(filepath.Join(o.repo, "CLAUDE.md")) {
			name = "CLAUDE.md"
		}
	}
	path := filepath.Join(o.repo, name)
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return write{}, err
	}
	text := string(old)
	start := strings.Index(text, beginMarker)
	end := strings.Index(text, endMarker)
	if (start < 0) != (end < 0) || end < start {
		return write{}, fmt.Errorf("%s has an unmatched goracle marker; fix it by hand", path)
	}
	if start >= 0 {
		for _, m := range heldValues.FindAllStringSubmatch(text[start:end], -1) {
			o.lint, o.oracleFiles, o.gapCheck = cmp.Or(o.lint, m[1]), cmp.Or(o.oracleFiles, m[2]), cmp.Or(o.gapCheck, m[3])
		}
	}
	block, err := renderBlock(o, setup)
	if err != nil {
		return write{}, err
	}
	// The block takes the line end of the place it goes to, since git checks
	// files out with CRLF on some Windows machines.
	eol := "\n"
	if first, _, _ := strings.Cut(text[max(start, 0):], "\n"); strings.HasSuffix(first, "\r") {
		eol = "\r\n"
		block = strings.ReplaceAll(block, "\n", eol)
	}
	if start >= 0 {
		return write{path, text[:start] + strings.TrimSuffix(block, eol) + text[end+len(endMarker):]}, nil
	}
	if text != "" {
		text = strings.TrimRight(text, "\r\n") + eol + eol
	}
	return write{path, text + block}, nil
}

// heldValues matches the lines of a block that hold the flag values, so a
// run without a flag keeps what an earlier run wrote.
var heldValues = regexp.MustCompile("(?m)^(?:it:| ) `(.*)`\\. Fix every report\\.|^(?:- )?Oracle files: `(.*)`\\. Gap check: `(.*)`\\.\r?$")

func renderBlock(o options, setup string) (string, error) {
	b, err := os.ReadFile(setup)
	if err != nil {
		return "", err
	}
	_, rest, begins := strings.Cut(string(b), beginMarker)
	block, _, ends := strings.Cut(rest, endMarker)
	if !begins || !ends {
		return "", fmt.Errorf("%s has no instruction block", setup)
	}
	return strings.NewReplacer(
		oracleFilesPlaceholder, cmp.Or(o.oracleFiles, "*_oracle_test.go"),
		gapCheckPlaceholder, cmp.Or(o.gapCheck, gapCheckPlaceholder),
		lintPlaceholder, cmp.Or(o.lint, lintPlaceholder),
	).Replace(beginMarker + block + endMarker + "\n"), nil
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
