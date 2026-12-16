// Package reuse keeps the evidence of mutant runs between checks of one Go
// package, and runs those checks in an optional per-package daemon.
//
// The store is a cache, never the record. An entry is found by a key that the
// caller derives from Fingerprint, so an entry is reachable only while every
// input the fingerprint covers is unchanged. An entry that fails its checksum
// is a miss. Each package has its own state directory under the cache root:
// its entries, and its daemon's lock, address, and log.
//
// See docs/reuse.md for usage and limits.
package reuse

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chrisprijic/goracle/internal/protocol"
)

const (
	// keepUnused is how long an entry no check has read or written survives.
	keepUnused = 14 * 24 * time.Hour
	// pruneEvery spaces the sweeps that remove unused entries.
	pruneEvery = 24 * time.Hour
	// touchAfter spaces the use-time updates of an entry that keeps being read.
	touchAfter = 24 * time.Hour
	// tempAge is how old a writer's temporary file must be before a sweep
	// counts its writer as dead.
	tempAge    = time.Hour
	entryMagic = "oracle-gaps evidence 1\n"
)

// state is one package's directory under the cache root.
type state struct {
	pkg string // the package directory's real path
	dir string
}

func stateOf(pkg string) (state, error) {
	if !filepath.IsAbs(pkg) {
		return state{}, fmt.Errorf("package directory %q is not absolute", pkg)
	}
	real, err := filepath.EvalSymlinks(pkg)
	if err != nil {
		return state{}, err
	}
	root, err := cacheRoot()
	if err != nil {
		return state{}, err
	}
	return state{pkg: real, dir: filepath.Join(root, digest(real)[:24])}, nil
}

func cacheRoot() (string, error) {
	if dir := os.Getenv(string(protocol.GapsCache)); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the evidence store (set %s): %w", protocol.GapsCache, err)
	}
	return filepath.Join(dir, "oracle-gaps"), nil
}

func (st state) path(name string) string { return filepath.Join(st.dir, name) }

// prepare makes the state directory and names its package for a reader.
func (st state) prepare() error {
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		return err
	}
	name := st.path("package")
	if b, err := os.ReadFile(name); err == nil && string(b) == st.pkg+"\n" {
		return nil
	}
	return writeAtomic(name, []byte(st.pkg+"\n"))
}

// Store holds one package's entries. Its methods are safe for concurrent use
// by goroutines and by processes: each entry is its own file, written whole
// under a temporary name and renamed into place.
type Store struct {
	dir string
}

// Open opens the store of the package in directory pkg, an absolute path. It
// also removes, at most once a day, every entry under the cache root that no
// check has used for two weeks.
func Open(pkg string) (*Store, error) {
	st, err := stateOf(pkg)
	if err != nil {
		return nil, err
	}
	if err := st.prepare(); err != nil {
		return nil, err
	}
	s := &Store{dir: st.path("entries")}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	prune(filepath.Dir(st.dir), time.Now())
	return s, nil
}

func (s *Store) file(sum string) string { return filepath.Join(s.dir, sum[:2], sum) }

// Get returns the data stored under key. A missing, truncated, or altered
// entry is a miss.
func (s *Store) Get(key string) ([]byte, bool) {
	sum := digest(key)
	name := s.file(sum)
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, false
	}
	data, ok := decodeEntry(b, sum)
	if !ok {
		return nil, false
	}
	if info, err := os.Stat(name); err == nil && time.Since(info.ModTime()) > touchAfter {
		now := time.Now()
		_ = os.Chtimes(name, now, now)
	}
	return data, true
}

// Put stores data under key, replacing any entry the key had. A reader sees
// the old entry or the new one, never part of either. On Windows, where
// another process reading or replacing the entry at that moment blocks the
// replacement, the entry in place stays.
func (s *Store) Put(key string, data []byte) error {
	sum := digest(key)
	name := s.file(sum)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	return writeAtomic(name, encodeEntry(sum, data))
}

// Delete removes the entry under key, if there is one.
func (s *Store) Delete(key string) error {
	if err := os.Remove(s.file(digest(key))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func encodeEntry(keySum string, data []byte) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s%s\n%s\n%d\n", entryMagic, keySum, digestBytes(data), len(data))
	b.Write(data)
	return b.Bytes()
}

// decodeEntry returns an entry's data when the entry is whole and belongs to
// keySum.
func decodeEntry(b []byte, keySum string) ([]byte, bool) {
	rest, ok := bytes.CutPrefix(b, []byte(entryMagic))
	if !ok {
		return nil, false
	}
	var fields [3]string
	for i := range fields {
		line, after, ok := bytes.Cut(rest, []byte("\n"))
		if !ok {
			return nil, false
		}
		fields[i], rest = string(line), after
	}
	n, err := strconv.Atoi(fields[2])
	if err != nil || fields[0] != keySum || n != len(rest) || fields[1] != digestBytes(rest) {
		return nil, false
	}
	return rest, true
}

// writeAtomic writes a file whole: a temporary file in the same directory,
// renamed over the name.
//
// Windows refuses a rename over a file that another process has open, or
// is renaming over at the same moment. Each file written here is named for
// what it holds: an entry for its key, the package file for its package,
// the address for the package's socket. So a file already in place serves
// as well as this one, and the write gives way to it.
func writeAtomic(name string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if err = os.Rename(f.Name(), name); err == nil {
			return nil
		}
		if _, serr := os.Stat(name); serr == nil {
			err = nil
		}
	}
	os.Remove(f.Name())
	return err
}

// prune removes the entries under root that no check has used for keepUnused,
// and the temporary files of writers that died. A stamp file spaces the
// sweeps. It only removes files, so two sweeps at once are harmless, and an
// entry a sweep removes while another process reads it costs that process
// one recomputation.
func prune(root string, now time.Time) {
	stamp := filepath.Join(root, "pruned")
	if info, err := os.Stat(stamp); err == nil && now.Sub(info.ModTime()) < pruneEvery {
		return
	}
	if err := os.WriteFile(stamp, nil, 0o600); err != nil {
		return
	}
	_ = os.Chtimes(stamp, now, now)
	packages, _ := filepath.Glob(filepath.Join(root, "*", "entries"))
	for _, entries := range packages {
		_ = filepath.WalkDir(entries, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			age := now.Sub(info.ModTime())
			temp := strings.HasPrefix(d.Name(), ".tmp-")
			if temp && age > tempAge || !temp && age > keepUnused {
				os.Remove(path)
			}
			return nil
		})
	}
}

func digest(s string) string { return digestBytes([]byte(s)) }

func digestBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
