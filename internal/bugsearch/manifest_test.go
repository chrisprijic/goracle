package bugsearch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodSHA = "0123456789abcdef0123456789abcdef01234567"

func manifestJSON(t *testing.T, edit func(map[string]any)) []byte {
	t.Helper()
	m := map[string]any{"name": "lib", "url": "u", "cutoff": goodSHA, "split": "train", "kind": "k", "area": "a", "hint": "h", "tsx": true}
	edit(m)
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseManifestNamesTheBadField(t *testing.T) {
	for _, c := range []struct {
		edit func(map[string]any)
		want string
	}{
		{func(m map[string]any) { m["extra"] = 1 }, `unknown field "extra"`},
		{func(m map[string]any) { m["cutoff"] = "abc" }, `"cutoff" must be a full 40-character sha`},
		{func(m map[string]any) { m["split"] = "dev" }, `"split" must be "train" or "test"`},
		{func(m map[string]any) { m["tsx"] = "yes" }, `"tsx" must be a boolean`},
		{func(m map[string]any) { m["setupTimeoutSec"] = 0 }, `"setupTimeoutSec" must be a positive number when present`},
		{func(m map[string]any) { m["setup"] = nil }, `"setup" must be an array of strings`},
		{func(m map[string]any) { m["treeSetup"] = []any{"ok", 1} }, `"treeSetup" must be an array of strings`},
		{func(m map[string]any) { m["weak"] = []string{"b1"} }, `"weak" has a bad class id "b1"`},
		{func(m map[string]any) { delete(m, "hint") }, `"hint" must be a string`},
		{func(m map[string]any) { m["live"] = []any{} }, `"live" must be an object when present`},
		{func(m map[string]any) { m["live"] = map[string]any{"base": goodSHA, "fixes": []string{"B1"}, "x": 1} }, `"live" has no field "x"`},
		{func(m map[string]any) { m["live"] = map[string]any{"base": goodSHA} }, `"live" has no field "fixes"`},
		{func(m map[string]any) { m["live"] = map[string]any{"base": "HEAD", "fixes": []string{}} }, `"live" base must be a full 40-character sha`},
		{func(m map[string]any) { m["live"] = map[string]any{"base": goodSHA, "fixes": []string{"B1", "B1"}} }, `"live" fixes lists a class id twice`},
	} {
		_, err := ParseManifest(manifestJSON(t, c.edit), "bench/lib/manifest.json")
		if err == nil || err.Error() != "bench/lib/manifest.json: "+c.want {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	for _, bad := range []string{"null", "[]", "{", ""} {
		if _, err := ParseManifest([]byte(bad), "m"); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	m, err := ParseManifest(manifestJSON(t, func(m map[string]any) {
		m["setupTimeoutSec"] = 1.5
		m["live"] = map[string]any{"base": goodSHA, "fixes": []string{"L1"}}
	}), "m")
	if err != nil || m.SetupTimeoutSec != 1.5 || m.Live.Fixes[0] != "L1" || m.Setup == nil || len(m.Weak) != 0 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestLoadBenchIsolatesABrokenFolder(t *testing.T) {
	root := t.TempDir()
	bench, keys := filepath.Join(root, "bench"), filepath.Join(root, "keys")
	write := func(p string, data []byte) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bench, "lib", "manifest.json"), manifestJSON(t, func(map[string]any) {}))
	write(filepath.Join(bench, "other", "manifest.json"), manifestJSON(t, func(map[string]any) {}))
	write(filepath.Join(bench, "live", "manifest.json"), manifestJSON(t, func(m map[string]any) {
		m["name"] = "live"
		m["live"] = map[string]any{"base": goodSHA, "fixes": []string{"L1"}}
	}))
	write(filepath.Join(bench, "notes", "README.md"), nil)
	b := LoadBench(bench, keys, filepath.Join(root, "cache"))
	if len(b.Repos) != 1 || b.Repos[0].Name != "lib" || b.Repos[0].Key != filepath.Join(keys, "lib", "key", "ANSWER-KEY.md") {
		t.Fatalf("repos %+v", b.Repos)
	}
	if _, err := b.Repo("other"); err == nil || !strings.Contains(err.Error(), `"name" is "lib" but the directory is "other"`) {
		t.Fatalf("other: %v", err)
	}
	if _, err := b.Repo("live"); err == nil || !strings.Contains(err.Error(), filepath.Join(keys, "live", "live", "L1.patch")) {
		t.Fatalf("live: %v", err)
	}
	if _, err := b.Repo("nope"); err == nil || err.Error() != `unknown repo "nope" (known: lib)` {
		t.Fatalf("nope: %v", err)
	}
}

func TestPublicBench(t *testing.T) {
	b := LoadBench("../../bench", t.TempDir(), t.TempDir())
	if len(b.Repos) != 68 || len(b.Failed) != 2 || b.Failed[0].Name != "emittery" || b.Failed[1].Name != "nanostores" {
		t.Fatalf("%d loaded, failed %+v", len(b.Repos), b.Failed)
	}
	for _, missing := range b.Failed {
		if !strings.Contains(missing.Error, ".patch") {
			t.Fatal(missing)
		}
	}
}
