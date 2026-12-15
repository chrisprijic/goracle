package bugsearch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeLock puts text in the lib snapshot lock under cache and returns its path.
func writeLock(t *testing.T, cache, text string) string {
	t.Helper()
	lock := filepath.Join(cache, "locks", "lib.snapshot.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return lock
}

// A lock that names no process is a dead run's: it is taken over at once,
// as upstream takes over a lock whose pid is not a number
// (snapshot.ts:66-73). Process ids are positive 32-bit numbers, and a
// signal sent to 0 or -1, or to a number that wraps to 0, reaches live
// processes, so such a lock would otherwise be held for ever.
func TestCorruptLockIsTakenOver(t *testing.T) {
	for _, text := range []string{"garbage", " ", "0 bad", "-1 bad", "4294967296 bad"} {
		cache := t.TempDir()
		lock := writeLock(t, cache, text)
		ctx, cancel := context.WithCancelCause(t.Context())
		release, err := lockRepo(ctx, cache, "lib", func(l string) { cancel(errors.New(l)) })
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		release()
		if exists(lock) {
			t.Fatalf("%q: release left the lock", text)
		}
	}
}

// A lock this run cannot write is removed, so no later run waits for it.
// With no room for any file, the lock is made but its mark is never written.
func TestFailedLockWriteLeavesNoLock(t *testing.T) {
	cache := t.TempDir()
	cmd := exec.Command("sh", "-c", `ulimit -f 0 && exec "$@"`, "sh",
		os.Args[0], "snapshot", "p-map", "--bench", filepath.Join("..", "..", "bench"), "--cache", cache, "--keys", t.TempDir())
	cmd.Env = append(os.Environ(), "BUGSEARCH_MAIN=1")
	out, _ := cmd.CombinedOutput()
	if code := cmd.ProcessState.ExitCode(); code != 1 || !strings.Contains(string(out), "cannot take the snapshot lock") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if exists(filepath.Join(cache, "locks", "p-map.snapshot.lock")) {
		t.Fatal("the failed write left its lock")
	}
}

// A clone that dies before it ends, as a stop kills it, leaves no folder:
// git cannot remove its own folder after SIGKILL.
func TestKilledCloneLeavesNoFolder(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nif [ \"$1\" = clone ]; then mkdir -p \"$5/.git\"; kill -KILL $$; fi\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	repos := t.TempDir()
	repo := &Repo{Manifest: Manifest{Name: "lib", URL: "https://example.invalid/lib.git"}, Full: filepath.Join(repos, "full")}
	if err := ensureClone(t.Context(), repo); err == nil {
		t.Fatal("a killed clone succeeded")
	}
	if left, _ := os.ReadDir(repos); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A stopped seal returns the stop's cause and changes no mode.
func TestStoppedSealChangesNothing(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(stopped)
	if _, _, err := digestSnapshot(ctx, dir); !errors.Is(err, stopped) {
		t.Fatalf("digest: %v", err)
	}
	if err := makeReadOnly(ctx, dir); !errors.Is(err, stopped) {
		t.Fatalf("seal: %v", err)
	}
	if st, err := os.Stat(file); err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("the stopped seal changed %s", file)
	}
}

// A wait for a live holder ends with the context and leaves its lock.
func TestLockWaitEndsWithItsContext(t *testing.T) {
	cache := t.TempDir()
	held := fmt.Sprintf("%d other-run", os.Getppid())
	lock := writeLock(t, cache, held)
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(t.Context())
	if _, err := lockRepo(ctx, cache, "lib", func(string) { cancel(stopped) }); !errors.Is(err, stopped) {
		t.Fatalf("got %v, want the context's cause", err)
	}
	if data, _ := os.ReadFile(lock); string(data) != held {
		t.Fatalf("the wait changed the lock: %q", data)
	}
}
