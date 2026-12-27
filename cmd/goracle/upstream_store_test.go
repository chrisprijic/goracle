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
	node, dir := upstream(t)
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
	for _, tc := range []struct{ name, xdg, local string }{
		{"XDG_CACHE_HOME", filepath.Join(home, "xdg"), ""},
		{"a relative XDG_CACHE_HOME", "relative", ""},
		{"LOCALAPPDATA", "", filepath.Join(home, "local")},
		{"neither", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(string(protocol.GapsCache), "")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CACHE_HOME", tc.xdg)
			t.Setenv("LOCALAPPDATA", tc.local)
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
