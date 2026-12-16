package bugsearch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// One run holds a repo's lock at a time, even when many start together on
// a lock file that a dead run left with any text in it. No holder lets go
// before the end, so a second holder would overlap the first. A run that
// finds the lock held stops waiting.
func TestLockHasOneHolderAtATime(t *testing.T) {
	for _, left := range []string{"garbage", "0 dead", "2147483647 dead"} {
		cache := t.TempDir()
		writeFiles(t, cache, map[string]string{"locks/lib.snapshot.lock": left})
		start := make(chan struct{})
		held := make(chan func(), 32)
		var wg sync.WaitGroup
		for range cap(held) {
			wg.Go(func() {
				ctx, cancel := context.WithCancelCause(t.Context())
				<-start
				if release, err := lockRepo(ctx, cache, "lib", func(l string) { cancel(errors.New(l)) }); err == nil {
					held <- release
				}
			})
		}
		close(start)
		wg.Wait()
		close(held)
		if len(held) != 1 {
			t.Errorf("%q: %d runs held the lock at once", left, len(held))
		}
		for release := range held {
			release()
		}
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

// A run waits while another holds the lock and ends its wait with its
// context. Once the holder lets go, the next run takes the lock at once.
func TestLockWaitEndsWithItsContext(t *testing.T) {
	cache := t.TempDir()
	release, err := lockRepo(t.Context(), cache, "lib", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(t.Context())
	if _, err := lockRepo(ctx, cache, "lib", func(string) { cancel(stopped) }); !errors.Is(err, stopped) {
		t.Fatalf("got %v, want the context's cause", err)
	}
	release()
	if err := lockFree(t, cache); err != nil {
		t.Fatal(err)
	}
}

// lockFree takes the lib lock under cache and lets it go, or says who held it.
func lockFree(t *testing.T, cache string) error {
	t.Helper()
	ctx, cancel := context.WithCancelCause(t.Context())
	release, err := lockRepo(ctx, cache, "lib", func(l string) { cancel(errors.New(l)) })
	if err == nil {
		release()
	}
	return err
}
