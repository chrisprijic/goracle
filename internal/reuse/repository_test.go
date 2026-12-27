package reuse

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/protocol"
)

func TestNormalizeRemote(t *testing.T) {
	for remote, want := range map[string]string{
		"git@github.com:TanStack/oracles.git":         "github.com/tanstack/oracles",
		"https://github.com/TanStack/oracles":         "github.com/tanstack/oracles",
		"https://token:x@github.com/TanStack/oracles": "github.com/tanstack/oracles",
		"ssh://git@github.com:22/TanStack/oracles/":   "github.com/tanstack/oracles",
		"/srv/git/Repo.git":                           "/srv/git/Repo",
	} {
		if got := normalizeRemote(remote); got != want {
			t.Errorf("%s is %s, want %s", remote, got, want)
		}
	}
}

// gitAt runs git in dir with fixed names and no user configuration.
func gitAt(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// commitAt makes a repository of dir, whose one commit holds text and two
// packages.
func commitAt(t *testing.T, dir, text string) {
	t.Helper()
	for name, text := range map[string]string{"text": text, "app/a.go": "package a\n", "lib/b.go": "package b\n"} {
		mustWrite(t, filepath.Join(dir, name), text)
	}
	gitAt(t, dir, "init", "--quiet")
	gitAt(t, dir, "add", ".")
	gitAt(t, dir, "commit", "--quiet", "--message=x")
}

// Every checkout of a repository opens one store for a package, and no other
// repository or package does. A git hook's variables name no repository.
func TestCheckoutsShareAStore(t *testing.T) {
	t.Setenv(string(protocol.GapsCache), t.TempDir())
	at := t.TempDir()
	dir := func(name string) string { return filepath.Join(at, name) }
	store := func(name string) string {
		t.Helper()
		s, err := Open(t.Context(), dir(name))
		if err != nil {
			t.Fatal(err)
		}
		return s.dir
	}
	commitAt(t, dir("main"), "one")
	gitAt(t, dir("main"), "worktree", "add", "--quiet", dir("worktree"))
	gitAt(t, at, "clone", "--quiet", "main", "clone")
	gitAt(t, at, "clone", "--quiet", "clone", "clone of a clone")
	commitAt(t, dir("other"), "two")
	mustWrite(t, dir("plain/app/a.go"), "package a\n")
	mustWrite(t, dir("copy/app/a.go"), "package a\n")
	check := func(when string) {
		t.Helper()
		want := store("main/app")
		for _, same := range []string{"worktree/app", "clone/app", "clone of a clone/app"} {
			if got := store(same); got != want {
				t.Errorf("%s: %s opens %s, want %s", when, same, got, want)
			}
		}
		for _, other := range []string{"main/lib", "other/app", "plain/app"} {
			if store(other) == want {
				t.Errorf("%s: %s opens the store of main/app", when, other)
			}
		}
	}
	check("without an origin")
	first := store("main/app")
	gitAt(t, dir("main"), "remote", "add", "origin", "git@github.com:o/r.git")
	check("with an origin")
	if store("main/app") == first {
		t.Error("the origin does not name the store")
	}
	gitAt(t, dir("other"), "remote", "add", "origin", "https://github.com/O/r")
	if store("other/app") != store("main/app") {
		t.Error("two spellings of an origin open two stores")
	}
	if store("plain/app") == store("copy/app") {
		t.Error("two folders outside git open one store")
	}
	t.Setenv("GIT_DIR", dir("main/.git"))
	if store("plain/app") == store("main/app") {
		t.Error("a hook's GIT_DIR names the store")
	}
}

// Quoted text doubles the separators of a Windows path.
func TestPortableQuotedText(t *testing.T) {
	repoA, repoB := repository{root: `C:\w\repo`}, repository{root: `D:\x`}
	stored := repoA.portable(`got "C:\\w\\repo\\a.go" in C:\w\repo\b.go`)
	if got, want := repoB.local(stored), `got "D:\\x\\a.go" in D:\x\b.go`; got != want {
		t.Errorf("it is %s in the other checkout, want %s", got, want)
	}
}

func TestPortableText(t *testing.T) {
	repoA, repoB := repository{root: filepath.FromSlash("/w/repo")}, repository{root: filepath.FromSlash("/x/a clone")}
	for text, want := range map[string]string{
		"/w/repo":                       "/x/a clone",
		"at /w/repo/a.go:3 and /w/repo": "at /x/a clone/a.go:3 and /x/a clone",
		"/w/repo/a:/w/repo/b":           "/x/a clone/a:/x/a clone/b",
		"/w/repo-2/a.go":                "/w/repo-2/a.go",
		"/mnt/w/repo/a.go":              "/mnt/w/repo/a.go",
		"file:///w/repo/a.go":           "file:///x/a%20clone/a.go",
		"file:///w/repo-2/a.go":         "file:///w/repo-2/a.go",
		"nothing":                       "nothing",
	} {
		// Windows writes some paths with its own separators and some with
		// slashes, and each keeps its spelling.
		for _, spell := range []func(string) string{filepath.FromSlash, filepath.ToSlash} {
			if strings.HasPrefix(text, "file:") {
				spell = filepath.ToSlash
			}
			stored := repoA.portable(spell(text))
			if got := repoA.local(stored); got != spell(text) {
				t.Errorf("%q comes back as %q", spell(text), got)
			}
			if got := repoB.local(stored); got != spell(want) {
				t.Errorf("%q is %q in the other checkout, want %q", spell(text), got, spell(want))
			}
		}
	}
}
