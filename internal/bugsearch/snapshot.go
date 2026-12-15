package bugsearch

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// SnapshotStatus is what a snapshot run did.
type SnapshotStatus string

const (
	Created  SnapshotStatus = "created"
	UpToDate SnapshotStatus = "up-to-date"
)

var tmpCounter atomic.Int64

func tmpName(path string) string {
	return fmt.Sprintf("%s.tmp-%d-%d", path, os.Getpid(), tmpCounter.Add(1))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// lockRepo takes <cache>/locks/<name>.snapshot.lock: a kernel lock on the
// open file, which the kernel drops when the run closes it or dies, so a
// dead run's lock is free at once. A run waiting for it says once which pid
// holds it, as the holder wrote it there, and the wait ends with ctx, with
// its cause. The file is never removed: a run that unlinked it could leave
// a waiter locking a file that no later run opens.
func lockRepo(ctx context.Context, cache, name string, log func(string)) (func(), error) {
	lock := filepath.Join(cache, "locks", name+".snapshot.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lock, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("%s: cannot take the snapshot lock %s: %w", name, lock, err)
	}
	for told := false; ; told = true {
		ok, err := tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("%s: cannot take the snapshot lock %s: %w", name, lock, err)
		}
		if ok {
			break
		}
		if !told {
			holder, _ := os.ReadFile(lock)
			log(fmt.Sprintf("%s: waiting for another snapshot run (pid %s) to end", name, cmp.Or(string(holder), "unknown")))
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, context.Cause(ctx)
		case <-time.After(100 * time.Millisecond):
		}
	}
	// The pid only names the holder to a waiting run.
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())), 0)
	return func() { _ = f.Close() }, nil
}

// SnapshotOptions configures one snapshot run.
type SnapshotOptions struct {
	Cache string
	Force bool
	Env   Env
	// Log takes progress and warnings.
	Log func(string)
}

// Snapshot clones the manifest URL, archives the cutoff into snap/, runs the
// setup, seals it and writes snap.done.json. A refused run changes nothing.
func Snapshot(ctx context.Context, repo *Repo, o SnapshotOptions) (SnapshotStatus, error) {
	release, err := lockRepo(ctx, o.Cache, repo.Name, o.Log)
	if err != nil {
		return "", err
	}
	defer release()
	return snapshotLocked(ctx, repo, o)
}

func snapshotLocked(ctx context.Context, repo *Repo, o SnapshotOptions) (SnapshotStatus, error) {
	done, err := readSnapDone(repo)
	if err != nil {
		return "", err
	}
	same := done != nil && done.sameInputs(repo.URL, repo.Cutoff, repo.Setup)
	if exists(repo.Snap) && !same && !o.Force {
		why := "its setup never finished"
		if done != nil {
			why = "was made from another url, cutoff or setup"
		}
		return "", fmt.Errorf("%s: %s exists but %s; rerun with --force to rebuild it", repo.Name, repo.Snap, why)
	}
	if err := ensureClone(ctx, repo); err != nil {
		return "", err
	}
	if exists(repo.Snap) {
		if same && !o.Force {
			return UpToDate, makeReadOnly(ctx, repo.Snap)
		}
		if err := removeTree(repo.Snap); err != nil {
			return "", err
		}
	}
	if err := os.RemoveAll(repo.Done); err != nil {
		return "", err
	}
	tmp := tmpName(repo.Snap)
	if err := os.Mkdir(tmp, 0o755); err != nil {
		return "", err
	}
	if err := archiveInto(ctx, repo.Full, repo.Cutoff, tmp); err != nil {
		_ = removeTree(tmp)
		return "", err
	}
	// Setup runs at the final path: installers write absolute paths.
	if err := os.Rename(tmp, repo.Snap); err != nil {
		return "", err
	}
	timeout, err := setupTimeoutSec(repo, o.Env)
	if err != nil {
		return "", err
	}
	if err := runSetup(ctx, repo.Setup, repo.Snap, repo.Name+": setup command", "", timeout, nil, o.Log); err != nil {
		return "", err
	}
	if !isDir(repo.Snap) {
		return "", fmt.Errorf("%s: %s vanished during setup", repo.Name, repo.Snap)
	}
	// Hash after setup, then seal, and only then publish the marker.
	files, hash, err := digestSnapshot(ctx, repo.Snap)
	if err == nil {
		err = makeReadOnly(ctx, repo.Snap)
	}
	if err != nil {
		return "", fmt.Errorf("%s: the seal of %s failed: %w", repo.Name, repo.Snap, err)
	}
	sealed := SnapDone{URL: repo.URL, Cutoff: repo.Cutoff, Setup: repo.Setup, ContentHash: hash, Files: files, Seal: randomHex(16)}
	data, err := json.MarshalIndent(sealed, "", " ")
	if err != nil {
		return "", err
	}
	marker := tmpName(repo.Done)
	defer os.Remove(marker)
	if err := os.WriteFile(marker, data, 0o644); err != nil {
		return "", err
	}
	// The rename is the commit point: a stopped run publishes nothing, even
	// one whose seal and marker are written.
	if err := context.Cause(ctx); err != nil {
		return "", err
	}
	return Created, os.Rename(marker, repo.Done)
}

// ensureClone makes the full clone (a new one when the URL changed), fetches
// a missing cutoff or live base by sha, and builds or clears the live chain.
func ensureClone(ctx context.Context, repo *Repo) error {
	origin, err := git(ctx, repo.Full, "config", "--get", "remote.origin.url")
	if err != nil {
		return err
	}
	if strings.TrimSpace(origin.Stdout) != repo.URL {
		if err := removeTree(repo.Full); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(repo.Full), 0o755); err != nil {
			return err
		}
		tmp := tmpName(repo.Full)
		// A clone killed by a limit or a stop cannot remove its own folder.
		defer removeTree(tmp)
		if _, err := output(ctx, repo.Name+": git clone", "git", []string{"clone", "--no-checkout", "--quiet", repo.URL, tmp}, RunOptions{}); err != nil {
			return err
		}
		if err := os.Rename(tmp, repo.Full); err != nil {
			return err
		}
	}
	has := func(sha SHA) (bool, error) {
		r, err := git(ctx, repo.Full, "cat-file", "-e", string(sha)+"^{commit}")
		return err == nil && r.Code == 0, err
	}
	need := func(sha SHA, what string) error {
		if ok, err := has(sha); ok || err != nil {
			return err
		}
		if _, err := git(ctx, repo.Full, "fetch", "--quiet", "origin", string(sha)); err != nil {
			return err
		}
		if ok, err := has(sha); ok || err != nil {
			return err
		}
		return fmt.Errorf("%s: %s %s is not in %s", repo.Name, what, sha, repo.URL)
	}
	if err := need(repo.Cutoff, "cutoff"); err != nil {
		return err
	}
	if repo.LiveFixes == nil {
		return clearLive(ctx, repo.Full)
	}
	if err := need(repo.LiveFixes.Base, "live base"); err != nil {
		return err
	}
	return buildLive(ctx, repo.Full, repo.LiveFixes)
}
