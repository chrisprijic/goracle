package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/internal/reuse"
)

// A package's results are in the folder that upstream uses for one at that
// path in that repository: the same cache directory, and the same name.
func TestUpstreamStore(t *testing.T) {
	node, dir := upstreamCheck(t)
	temp := t.TempDir()
	repo := func(name, origin string) string {
		at := filepath.Join(temp, name)
		if err := os.MkdirAll(filepath.Join(at, "a & b", "pkg"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitAt(t, at, "init", "--quiet")
		gitAt(t, at, "commit", "--quiet", "--allow-empty", "--message="+name)
		if origin != "" {
			gitAt(t, at, "remote", "add", "origin", origin)
		}
		return at
	}
	local := repo("local", "")
	pkgs := []string{local, filepath.Join(local, "a & b", "pkg"), temp}
	for i, origin := range []string{
		"git@github.com:Owner/Repo.git", "https://token:x@github.com/Owner/Repo/", "ssh://git@host.example:2222/Owner/Repo.git",
		"host:22/Owner", "/srv/git/Repo.git", "file:///srv/git/A%20b", "../sibling",
		local, "file://" + filepath.ToSlash(local), filepath.Join(temp, "cloned 0"),
	} {
		pkgs = append(pkgs, filepath.Join(repo(fmt.Sprint("cloned ", i), origin), "a & b", "pkg"))
	}

	home := t.TempDir()
	config := filepath.Join(home, "config")
	if err := os.WriteFile(config, []byte("[remote \"origin\"]\n\turl = https://host.example/from/config\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, xdg, local, config, hook string }{
		{name: "XDG_CACHE_HOME", xdg: filepath.Join(home, "xdg")},
		{name: "a relative XDG_CACHE_HOME", xdg: "relative"},
		{name: "LOCALAPPDATA", local: filepath.Join(home, "local")},
		{name: "neither"},
		{name: "a Git configuration", config: config},
		{name: "a Git hook", hook: filepath.Join(local, ".git")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(string(protocol.GapsCache), "")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CACHE_HOME", tc.xdg)
			t.Setenv("LOCALAPPDATA", tc.local)
			if tc.config != "" {
				t.Setenv("GIT_CONFIG_GLOBAL", tc.config)
			}
			if tc.hook != "" {
				t.Setenv("GIT_DIR", tc.hook)
			}
			cmd := exec.Command(node, append([]string{"testdata/upstream/store.mjs", dir}, pkgs...)...)
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if err := json.Unmarshal(out, &want); err != nil || len(want) != len(pkgs) {
				t.Fatalf("store.mjs printed %d folders for %d packages: %v", len(want), len(pkgs), err)
			}
			for i, pkg := range pkgs {
				if !inside(home, want[i]) {
					t.Fatalf("upstream stores %s outside the test's folders, in %s", pkg, want[i])
				}
				// Two packages can share a store, so each is opened alone.
				if err := os.RemoveAll(filepath.Dir(want[i])); err != nil {
					t.Fatal(err)
				}
				if _, err := reuse.Open(t.Context(), pkg); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(want[i]); err != nil {
					t.Errorf("%s is not stored where upstream stores it: %v", pkg, err)
				}
			}
		})
	}
}
