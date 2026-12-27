package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// A stage is a folder that the runner reads: goracle's files at one version,
// as a plugin with its skills, and the cases in its evals folder. An agent
// can read the plugin, as an installed module, but not that folder.
type stage struct{ dir string }

// newStage makes a stage in dir. It holds the revision rev, or the working
// tree when rev is empty. This repository's own evals stay out, since they
// hold the replies that the graders expect.
func newStage(ctx context.Context, dir, rev string) (stage, error) {
	st := stage{dir}
	fill := st.fromTree
	if rev != "" {
		fill = func(ctx context.Context) error { return st.fromRevision(ctx, rev) }
	}
	if err := fill(ctx); err != nil {
		return st, err
	}
	return st, writeJSON(filepath.Join(dir, ".claude-plugin", "plugin.json"), map[string]string{
		"name": "goracle", "version": "0.0.0", "description": "Oracles for Go",
	})
}

func (st stage) fromTree(ctx context.Context) error {
	out, err := gitOutput(ctx, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for name := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if strings.HasPrefix(name, "evals/") {
			continue
		}
		err := copyFile(filepath.Join(st.dir, name), name)
		if err != nil && !errors.Is(err, os.ErrNotExist) { // Git lists a deleted file until the deletion is staged
			return err
		}
	}
	return nil
}

func (st stage) fromRevision(ctx context.Context, rev string) error {
	out, err := gitOutput(ctx, "archive", "--format=zip", rev, "--", ".", ":!evals")
	if err != nil {
		return err
	}
	files, err := zip.NewReader(strings.NewReader(out), int64(len(out)))
	if err != nil {
		return err
	}
	return os.CopyFS(st.dir, files)
}

// grants are the tools that the runner grants. A grant reaches every case of
// a run, so each case refuses those that it does not list.
var grants = []string{"Bash", "Write", "Edit"}

// add writes a case for the runner. files are in the agent's folder when it
// starts, beside a copy of the fixture.
func (st stage) add(name, prompt string, tools []string, graders []map[string]any, fixture string, files map[string]string) error {
	dir := filepath.Join(st.dir, "evals", name)
	start := filepath.Join(dir, "start")
	if err := os.MkdirAll(start, 0o755); err != nil {
		return err
	}
	if fixture != "" {
		if err := copyFixture(start, fixture, st.dir); err != nil {
			return err
		}
	}
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(start, file), []byte(text), 0o644); err != nil {
			return err
		}
	}
	script := "cp -R '" + strings.ReplaceAll(start, "'", `'\''`) + "/.' .\n"
	if err := os.WriteFile(filepath.Join(dir, "start.sh"), []byte(script), 0o644); err != nil {
		return err
	}
	// JSON is YAML too.
	return writeJSON(filepath.Join(dir, "case.yaml"), map[string]any{
		"schema_version": "1.1",
		"name":           name,
		"context":        map[string]any{"scaffold_script": "start.sh"},
		"execution": map[string]any{
			"prompt":          prompt,
			"max_turns":       60,
			"timeout_seconds": 900,
			"allowed_tools":   append([]string{"Read", "Glob", "Grep", "Skill"}, tools...),
			"disallowed_tools": slices.DeleteFunc(slices.Clone(grants), func(tool string) bool {
				return slices.Contains(tools, tool)
			}),
		},
		"graders": graders,
	})
}

// addCase writes one of the suite's cases.
func (st stage) addCase(s suite, c evalCase) error {
	var graders []map[string]any
	for _, name := range c.Graders {
		graders = append(graders, s.graders[name].entry(name))
	}
	return st.add(c.Name, c.Prompt, c.Tools, graders, filepath.Join(s.dir, "fixtures", c.Fixture), nil)
}

// entry is the grader as the runner reads it.
func (g grader) entry(name string) map[string]any {
	entry := map[string]any{"name": name}
	if g.rubric != "" {
		entry["type"], entry["criteria"], entry["focus"] = "llm", g.rubric, "last_message"
	}
	maps.Copy(entry, g.settings)
	return entry
}

// copyFixture copies a fixture to dir. Its module requires goracle, which it
// finds in the folder goracle.
func copyFixture(dir, fixture, goracle string) error {
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "go.mod"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "\nreplace github.com/chrisprijic/goracle => %q\n", filepath.ToSlash(goracle))
	if closed := f.Close(); err == nil {
		err = closed
	}
	return err
}

func copyFile(to, from string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closed := out.Close(); err == nil {
		err = closed
	}
	return err
}

func writeJSON(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return os.WriteFile(name, append(b, '\n'), 0o644)
}

func gitOutput(ctx context.Context, args ...string) (string, error) {
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", args[0], err, stderr.String())
	}
	return string(out), nil
}
