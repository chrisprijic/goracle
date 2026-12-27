// Package reuse keeps the evidence of mutant runs between checks of one Go
// package, and runs those checks in an optional per-package daemon.
//
// The store is a cache, never the record. An entry is found by a key that the
// caller derives from Inputs, so an entry is reachable only while every input
// they cover is unchanged. An entry that fails its checksum
// is a miss. The checkouts of a repository on one machine share the store of
// each package in it. Each checkout has its own daemon.
//
// See docs/reuse.md for usage and limits.
package reuse

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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

// StatePrefix starts the name of each folder and file that goracle gaps
// makes in the OS temporary directory. It is not upstream's oracle-gaps-,
// since a folder can hold both a Go and a TypeScript package, whose daemons
// would then take each other's lock.
const StatePrefix = "goracle-gaps-"

// state is what one checkout of a package holds that others do not share:
// its daemon's lock, socket and log, and its reports.
type state struct {
	pkg string // the package directory's real path
	dir string
}

func stateOf(pkg string) (state, error) {
	pkg, err := realDir(pkg)
	if err != nil {
		return state{}, err
	}
	// Users of one machine can share a temporary directory.
	return state{pkg: pkg, dir: filepath.Join(os.TempDir(), StatePrefix+digest(fmt.Sprint(os.Getuid(), " ", pkg))[:12])}, nil
}

func (st state) path(name string) string { return filepath.Join(st.dir, name) }

// prepare makes the state directory, which only this user can enter, and
// names its package for a reader.
func (st state) prepare() error {
	if err := privateDir(st.dir); err != nil {
		return err
	}
	return label(st.dir, st.pkg)
}

// NewReport names a new directory for a report of the package in directory
// pkg (absolute), under the package's state directory.
func NewReport(pkg string) (string, error) {
	st, err := stateOf(pkg)
	if err != nil {
		return "", err
	}
	if err := st.prepare(); err != nil {
		return "", err
	}
	var tail [4]byte
	rand.Read(tail[:])
	at := strings.ReplaceAll(time.Now().UTC().Format("2006-01-02T15-04-05.000Z"), ".", "-")
	return st.path(filepath.Join("out", at+"-"+hex.EncodeToString(tail[:]))), nil
}

func realDir(pkg string) (string, error) {
	if !filepath.IsAbs(pkg) {
		return "", fmt.Errorf("package directory %q is not absolute", pkg)
	}
	return filepath.EvalSymlinks(pkg)
}

// label writes what a directory is for into it, for a person who finds it.
func label(dir, text string) error {
	name := filepath.Join(dir, "package")
	if b, err := os.ReadFile(name); err == nil && string(b) == text+"\n" {
		return nil
	}
	return writeAtomic(name, []byte(text+"\n"))
}

// cacheRoot holds the stores of every package. It is where upstream keeps
// its own, and their files do not meet: upstream's are named evidence.
func cacheRoot() (string, error) {
	if dir := os.Getenv(string(protocol.GapsCache)); dir != "" {
		return filepath.Abs(dir)
	}
	if dir := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && dir != "" {
		return filepath.Join(dir, "oracle-gaps"), nil
	}
	if dir := os.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "oracle-gaps"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the evidence store (set %s): %w", protocol.GapsCache, err)
	}
	return filepath.Join(home, ".cache", "oracle-gaps"), nil
}

// Store holds one package's entries, for every checkout of its repository.
// Its methods are safe for concurrent use by goroutines and by processes:
// each entry is its own file, written whole under a temporary name and
// renamed into place.
type Store struct {
	dir string
}

// Open opens the store of the package in directory pkg, an absolute path. It
// also removes, at most once a day, every entry under the cache root that no
// check has used for two weeks.
func Open(ctx context.Context, pkg string) (*Store, error) {
	pkg, err := realDir(pkg)
	if err != nil {
		return nil, err
	}
	repo := repositoryOf(ctx, pkg)
	path, err := filepath.Rel(repo.root, pkg)
	if err != nil {
		return nil, err
	}
	root, err := cacheRoot()
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(path)
	dir := filepath.Join(root, "store", repo.storeKey(path))
	s := &Store{dir: filepath.Join(dir, "entries")}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	if err := label(dir, repo.identity+" "+path); err != nil {
		return nil, err
	}
	prune(root, time.Now())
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
// what it holds: an entry for its key, the package file for its package. So a
// file already in place serves as well as this one, and the write gives way
// to it.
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
	packages, _ := filepath.Glob(filepath.Join(root, "store", "*", "entries"))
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
