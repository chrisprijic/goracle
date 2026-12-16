package bugsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A snapshot is hashed when its setup finishes, made read-only (write bits
// removed outside node_modules directories) and checked again before
// anything is scored against it. node_modules directories are neither hashed
// nor re-moded: installers link their files from shared stores.

// SnapDone is snap.done.json: the setup inputs, the digest and this build's seal id.
type SnapDone struct {
	URL    string   `json:"url"`
	Cutoff SHA      `json:"cutoff"`
	Setup  []string `json:"setup"`
	// ContentHash is sha256 over the sorted Files lines.
	ContentHash string `json:"contentHash"`
	// Files maps a slash path to "file:<exec 0|1>:<sha256>" or "link:<target>".
	Files map[string]string `json:"files"`
	// Seal is new for each finished build; trees are keyed by it.
	Seal string `json:"seal"`
}

func (d SnapDone) sameInputs(url string, cutoff SHA, setup []string) bool {
	a, _ := json.Marshal([]any{d.URL, d.Cutoff, d.Setup})
	b, _ := json.Marshal([]any{url, cutoff, setup})
	return string(a) == string(b)
}

const skippedDir = "node_modules"

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// digestSnapshot hashes every file and symlink under root outside
// node_modules directories. It stops when ctx ends, with its cause.
func digestSnapshot(ctx context.Context, root string) (map[string]string, string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := context.Cause(ctx); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if d.IsDir() && d.Name() == skippedDir {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			files[rel] = "link:" + target
		case d.Type().IsRegular():
			info, err := d.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			exec := 0
			if info.Mode()&0o111 != 0 {
				exec = 1
			}
			files[rel] = fmt.Sprintf("file:%d:%s", exec, sha256Hex(data))
		}
		return nil
	})
	return files, hashFiles(files), err
}

// hashFiles is sha256 over "path NUL entry LF" in path order.
func hashFiles(files map[string]string) string {
	h := sha256.New()
	for _, k := range sortedKeys(files) {
		fmt.Fprintf(h, "%s\x00%s\n", k, files[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sortedKeys are m's keys in the order upstream's Object.keys(m).sort() gives.
func sortedKeys[V any](m map[string]V) []string {
	return slices.SortedFunc(maps.Keys(m), compareUTF16)
}

// DigestDiff names the paths whose entry differs between sealed and current.
type DigestDiff struct {
	Changed, Added, Removed []string
}

func (d DigestDiff) empty() bool { return len(d.Changed)+len(d.Added)+len(d.Removed) == 0 }

func diffFiles(want, got map[string]string) DigestDiff {
	var d DigestDiff
	for _, k := range sortedKeys(want) {
		if g, ok := got[k]; !ok {
			d.Removed = append(d.Removed, k)
		} else if g != want[k] {
			d.Changed = append(d.Changed, k)
		}
	}
	for _, k := range sortedKeys(got) {
		if _, ok := want[k]; !ok {
			d.Added = append(d.Added, k)
		}
	}
	return d
}

// eachEntry visits every directory and file under path, links not followed,
// skipping node_modules directories and all they hold. It stops when ctx
// ends, with its cause.
func eachEntry(ctx context.Context, path string, f func(p string, mode fs.FileMode) error) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) || (err == nil && st.Mode()&fs.ModeSymlink != 0) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.IsDir() && filepath.Base(path) == skippedDir {
		return nil
	}
	if err := f(path, st.Mode()); err != nil || !st.IsDir() {
		return err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := eachEntry(ctx, filepath.Join(path, e.Name()), f); err != nil {
			return err
		}
	}
	return nil
}

// makeReadOnly removes the write bits outside node_modules directories;
// execute bits stay. It stops when ctx ends, with its cause.
func makeReadOnly(ctx context.Context, path string) error {
	return eachEntry(ctx, path, func(p string, mode fs.FileMode) error {
		return os.Chmod(p, (mode&fs.ModePerm|mode&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky))&^0o222)
	})
}

// makeWritable gives the owner rwx on every directory under path, so it can be removed.
func makeWritable(path string) {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if info, ierr := d.Info(); ierr == nil {
				_ = os.Chmod(p, info.Mode()&fs.ModePerm|0o700)
			}
		}
		return nil
	})
}

// removeTree removes a path, read-only or not; a path already gone is left so.
func removeTree(path string) error {
	if _, err := os.Lstat(path); err != nil {
		return nil
	}
	makeWritable(path)
	return os.RemoveAll(path)
}

// readSnapDone is the sealed marker, or nil when there is none or it is torn.
func readSnapDone(repo *Repo) (*SnapDone, error) {
	data, err := os.ReadFile(repo.Done)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var d SnapDone
	if json.Unmarshal(data, &d) != nil || d.ContentHash == "" || d.Files == nil || d.Seal == "" {
		return nil, nil
	}
	return &d, nil
}

// assertSnapshotIntact refuses a snapshot that is unfinished, gone or changed since its seal.
func assertSnapshotIntact(ctx context.Context, repo *Repo) (*SnapDone, error) {
	done, err := readSnapDone(repo)
	if err != nil {
		return nil, err
	}
	var detail string
	var d DigestDiff
	switch {
	case done == nil:
		detail = "no finished snapshot"
	case !exists(repo.Snap):
		detail = repo.Snap + " is missing"
		d.Removed = sortedKeys(done.Files)
	default:
		got, _, err := digestSnapshot(ctx, repo.Snap)
		if err != nil {
			return nil, err
		}
		if d = diffFiles(done.Files, got); d.empty() {
			return done, nil
		}
		detail = repo.Snap + " changed since its setup finished"
	}
	list := func(label string, names []string) string {
		if len(names) == 0 {
			return ""
		}
		return "; " + label + ": " + strings.Join(names, ", ")
	}
	return nil, fmt.Errorf("%s: refusing to score: %s%s%s%s. Rebuild the snapshot with: goracle bug-search snapshot %s --force",
		repo.Name, detail, list("changed", d.Changed), list("added", d.Added), list("removed", d.Removed), repo.Name)
}
