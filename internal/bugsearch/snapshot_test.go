package bugsearch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// A lock that names no pid is a dead run's: it is taken over at once, as
// upstream takes over a lock whose pid is not a number (snapshot.ts:66-73).
func TestCorruptLockIsTakenOver(t *testing.T) {
	cache := t.TempDir()
	lock := writeLock(t, cache, "garbage")
	ctx, cancel := context.WithCancelCause(t.Context())
	release, err := lockRepo(ctx, cache, "lib", func(l string) { cancel(errors.New(l)) })
	if err != nil {
		t.Fatal(err)
	}
	release()
	if exists(lock) {
		t.Fatal("release left the lock")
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
