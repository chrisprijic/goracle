package upstream

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// The skills tell an agent to set the fields that the names table gives, so
// each of them exists.
func TestNamesExist(t *testing.T) {
	exists := map[string]bool{"Calibration": true, "Corrupt": true} // a type and a function
	for _, typ := range []reflect.Type{
		reflect.TypeFor[goracle.Property[int, int]](),
		reflect.TypeFor[goracle.Enumerated[int]](),
		reflect.TypeFor[goracle.Generated[int]](),
	} {
		for f := range typ.Fields() {
			exists[f.Name] = true
			if f.Type.Kind() == reflect.Struct {
				for sub := range f.Type.Fields() {
					exists[f.Name+"."+sub.Name] = true
				}
			}
		}
	}
	goName := regexp.MustCompile("^`([A-Z][A-Za-z.]*)")
	for i := 1; i < len(names); i += 2 {
		if m := goName.FindStringSubmatch(names[i]); m != nil && !exists[m[1]] {
			t.Errorf("%s: goracle has no %s", names[i-1], m[1])
		}
	}
}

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
