package bugsearch

import (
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
	"syscall"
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

func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// lockRepo takes <cache>/locks/<name>.snapshot.lock, waiting while a live run
// holds it (saying so once) and taking over a lock whose holder is gone.
func lockRepo(cache, name string, log func(string)) (func(), error) {
	lock := filepath.Join(cache, "locks", name+".snapshot.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return nil, err
	}
	told := false
	for {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := f.WriteString(lockMark)
			if err := errors.Join(werr, f.Close()); err != nil {
				return nil, err
			}
			return func() { _ = os.Remove(lock) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("%s: cannot take the snapshot lock %s: %w", name, lock, err)
		}
		// A lock still being written reads as pid 0, this process's own group: held.
		data, _ := os.ReadFile(lock)
		text := string(data)
		holder, _ := strconv.Atoi(strings.SplitN(text, " ", 2)[0])
		gone := !alive(holder)
		if holder == os.Getpid() {
			gone = text != lockMark
		}
		if gone {
			_ = os.Remove(lock)
		} else if !told {
			log(fmt.Sprintf("%s: waiting for another snapshot run (pid %d) to end", name, holder))
			told = true
		}
		time.Sleep(100 * time.Millisecond)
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
func Snapshot(repo *Repo, o SnapshotOptions) (SnapshotStatus, error) {
	release, err := lockRepo(o.Cache, repo.Name, o.Log)
	if err != nil {
		return "", err
	}
	defer release()
	return snapshotLocked(repo, o)
}

func snapshotLocked(repo *Repo, o SnapshotOptions) (SnapshotStatus, error) {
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
	if err := ensureClone(repo); err != nil {
		return "", err
	}
	if exists(repo.Snap) {
		if same && !o.Force {
			return UpToDate, makeReadOnly(repo.Snap)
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
	if err := archiveInto(repo.Full, repo.Cutoff, tmp); err != nil {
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
	if err := runSetup(repo.Setup, repo.Snap, repo.Name+": setup command", "", timeout, nil, o.Log); err != nil {
		return "", err
	}
	if !isDir(repo.Snap) {
		return "", fmt.Errorf("%s: %s vanished during setup", repo.Name, repo.Snap)
	}
	// Hash after setup, then seal, and only then publish the marker.
	files, hash, err := digestSnapshot(repo.Snap)
	if err == nil {
		err = makeReadOnly(repo.Snap)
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
	if err := os.WriteFile(marker, data, 0o644); err != nil {
		return "", err
	}
	return Created, os.Rename(marker, repo.Done)
}

// ensureClone makes the full clone (a new one when the URL changed), fetches
// a missing cutoff or live base by sha, and builds or clears the live chain.
func ensureClone(repo *Repo) error {
	if strings.TrimSpace(git(repo.Full, "config", "--get", "remote.origin.url").Stdout) != repo.URL {
		if err := removeTree(repo.Full); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(repo.Full), 0o755); err != nil {
			return err
		}
		tmp := tmpName(repo.Full)
		r := runCapture("git", []string{"clone", "--no-checkout", "--quiet", repo.URL, tmp}, RunOptions{})
		if r.Code != 0 {
			return fmt.Errorf("%s: git clone failed: %s", repo.Name, strings.TrimSpace(r.Stderr))
		}
		if err := os.Rename(tmp, repo.Full); err != nil {
			return err
		}
	}
	need := func(sha SHA, what string) error {
		has := func() bool { return git(repo.Full, "cat-file", "-e", string(sha)+"^{commit}").Code == 0 }
		if has() {
			return nil
		}
		git(repo.Full, "fetch", "--quiet", "origin", string(sha))
		if !has() {
			return fmt.Errorf("%s: %s %s is not in %s", repo.Name, what, sha, repo.URL)
		}
		return nil
	}
	if err := need(repo.Cutoff, "cutoff"); err != nil {
		return err
	}
	if repo.LiveFixes == nil {
		return clearLive(repo.Full)
	}
	if err := need(repo.LiveFixes.Base, "live base"); err != nil {
		return err
	}
	return buildLive(repo.Full, repo.LiveFixes)
}
