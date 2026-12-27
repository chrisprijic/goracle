package upstream

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileSkills(t *testing.T) {
	checkout := t.TempDir()
	upstream := map[string]string{
		"skills/oracles-design/SKILL.md": "Load `oracles-design`.\nInstall with pnpm.\nWrite an oracle.\nMind widening.\n",
		"docs/instruments/index.md":      "Cards for `oracleProperty`.\n",
	}
	for _, name := range skillDocs {
		upstream["docs/"+name] = "Set `fixedSeeds`.\n"
	}
	for path, text := range upstream {
		path = filepath.Join(checkout, "packages", "oracles", filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const passages = `About this file.

=== skills/goracle-design/SKILL.md
--- upstream
Install with pnpm.
--- go
Install with go get.
--- upstream
Mind widening.
--- go
`
	files, err := CompileSkills(checkout, passages)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"skills/goracle-design/SKILL.md": "Load `goracle-design`.\nInstall with go get.\nWrite an oracle.\n",
		"docs/instruments/index.md":      "Cards for `goracle.Property`.\n",
		"docs/glossary.md":               "Set `FixedSeeds`.\n",
	} {
		if files[path] != want {
			t.Errorf("%s compiled to %q, want %q", path, files[path], want)
		}
	}
	if len(files) != len(upstream) {
		t.Errorf("%d files from %d", len(files), len(upstream))
	}

	// Upstream rewrote the text that a passage replaces.
	stale := passages + "--- upstream\nInstall with yarn.\n--- go\nInstall.\n"
	if _, err := CompileSkills(checkout, stale); err == nil || !strings.Contains(err.Error(), "Install with yarn.") {
		t.Errorf("a stale passage gave %v", err)
	}
}
