package bugsearch

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// lockMark is what this process writes in a lock: a lock with this pid and
// other text is a dead run's, since pids come back.
var lockMark = fmt.Sprintf("%d %s", os.Getpid(), randomHex(8))

// lockHolder reads a lock: the pid of its holder and whether the lock is
// still held. A lock still being written is empty and held. One that names
// no process id, which is a positive 32-bit number, is a dead run's.
func lockHolder(text string) (pid int, held bool) {
	if text == "" {
		return 0, true
	}
	field, _, _ := strings.Cut(text, " ")
	n, err := strconv.ParseInt(field, 10, 32)
	switch {
	case err != nil || n <= 0:
		return 0, false
	case int(n) == os.Getpid():
		return int(n), text == lockMark
	}
	return int(n), alive(int(n))
}

// lockRepo takes <cache>/locks/<name>.snapshot.lock, waiting while a live run
// holds it (saying so once) and taking over a lock whose holder is gone. The
// wait ends with ctx, with its cause.
func lockRepo(ctx context.Context, cache, name string, log func(string)) (func(), error) {
	lock := filepath.Join(cache, "locks", name+".snapshot.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	told := false
	for {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := f.WriteString(lockMark)
			err = errors.Join(werr, f.Close())
			if err == nil {
				return func() { _ = os.Remove(lock) }, nil
			}
			// A lock left empty would read as held by a run still writing it.
			_ = os.Remove(lock)
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("%s: cannot take the snapshot lock %s: %w", name, lock, err)
		}
		data, _ := os.ReadFile(lock)
		holder, held := lockHolder(string(data))
		if !held {
			_ = os.Remove(lock)
		} else if !told {
			log(fmt.Sprintf("%s: waiting for another snapshot run (pid %d) to end", name, holder))
			told = true
		}
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-time.After(100 * time.Millisecond):
		}
	}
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
	// A stopped run publishes nothing, even one whose seal finished.
	if err := context.Cause(ctx); err != nil {
		return "", err
	}
	marker := tmpName(repo.Done)
	if err := os.WriteFile(marker, data, 0o644); err != nil {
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
