package reuse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// volatileEnv are shell bookkeeping variables left out of a fingerprint. The
// go command gives a test binary its own PWD.
var volatileEnv = []string{"_", "OLDPWD", "PWD", "SHLVL"}

// sourceExt are the file kinds the go command builds into a package.
var sourceExt = []string{
	".go", ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx",
	".f", ".F", ".for", ".f90", ".s", ".S", ".sx", ".swig", ".swigcxx", ".syso",
}

// CodeIdentity is the SHA-256 of this process's executable, so evidence, a
// daemon and a report's identity are tied to the code that made them. Tests
// replace it.
var CodeIdentity = sync.OnceValues(func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	sum, err := fileSum(exe)
	if err != nil {
		return "", fmt.Errorf("hash this executable: %w", err)
	}
	return sum, nil
})

// listed is the part of `go list -json` a fingerprint reads.
type listed struct {
	Dir      string
	Standard bool
	Module   *struct {
		Path, Version, GoMod string
		Replace              *struct{ Path, Version string }
	}
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
}

// Fingerprint returns a digest of everything a test run of the package in
// directory pkg (absolute) can depend on that this package can observe: the
// executable's code, the Go toolchain and its settings, the process
// environment, the package's files and testdata tree, the sources of every
// local package it and its tests import, versions of module-cache
// dependencies, go.mod, go.sum, go.work, vendor/modules.txt, and each path in
// extra (a file or a directory tree; relative to pkg). A path that does not
// exist is an input too, so creating it changes the digest.
//
// It reads files every time and keeps no memo, so a changed file is always
// seen, whatever its timestamps say.
func Fingerprint(ctx context.Context, pkg string, extra []string) (string, error) {
	if !filepath.IsAbs(pkg) {
		return "", fmt.Errorf("package directory %q is not absolute", pkg)
	}
	target, err := filepath.EvalSymlinks(pkg)
	if err != nil {
		return "", err
	}
	code, err := CodeIdentity()
	if err != nil {
		return "", err
	}
	env, err := goEnv(ctx, pkg)
	if err != nil {
		return "", err
	}
	pkgs, err := goList(ctx, pkg)
	if err != nil {
		return "", err
	}
	m := manifest{h: sha256.New(), seen: map[string]bool{}}
	m.add("format", "1", "")
	m.add("code", code, "")
	m.add("package", target, "")
	for _, k := range sortedKeys(env) {
		m.add("go env", k, env[k])
	}
	vars := slices.Clone(os.Environ())
	slices.Sort(vars)
	for _, kv := range vars {
		k, v, _ := strings.Cut(kv, "=")
		if !slices.Contains(volatileEnv, k) {
			m.add("env", k, v)
		}
	}
	dirs := map[string][]string{pkg: nil} // a local package directory and its embedded files
	modules := map[string]bool{}          // go.mod files of local modules
	var cached []string                   // module-cache dependencies, by path and version
	for _, p := range pkgs {
		switch {
		case p.Standard:
		case within(p.Dir, env["GOMODCACHE"]):
			if p.Module != nil {
				v := p.Module.Path + "@" + p.Module.Version
				if r := p.Module.Replace; r != nil {
					v += " => " + r.Path + "@" + r.Version
				}
				cached = append(cached, v)
			}
		default:
			embeds := slices.Concat(p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles)
			dirs[p.Dir] = append(dirs[p.Dir], embeds...)
			if p.Module != nil && p.Module.GoMod != "" && !within(p.Module.GoMod, env["GOMODCACHE"]) {
				modules[p.Module.GoMod] = true
			}
		}
	}
	slices.Sort(cached)
	for _, v := range slices.Compact(cached) {
		m.add("cached module", v, "")
	}
	for _, mod := range sortedKeys(modules) {
		root := filepath.Dir(mod)
		for _, f := range []string{mod, filepath.Join(root, "go.sum"), filepath.Join(root, "vendor", "modules.txt")} {
			if err := m.tree("module file", f); err != nil {
				return "", err
			}
		}
	}
	if work := env["GOWORK"]; work != "" && work != "off" {
		for _, f := range []string{work, work + ".sum"} {
			if err := m.tree("workspace file", f); err != nil {
				return "", err
			}
		}
	}
	for _, dir := range sortedKeys(dirs) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		if err := m.packageDir(dir, real == target); err != nil {
			return "", err
		}
		embeds := slices.Clone(dirs[dir])
		slices.Sort(embeds)
		for _, f := range slices.Compact(embeds) {
			if err := m.tree("embedded file", filepath.Join(dir, f)); err != nil {
				return "", err
			}
		}
	}
	paths := slices.Clone(extra)
	slices.Sort(paths)
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			p = filepath.Join(pkg, p)
		}
		if err := m.tree("declared input", filepath.Clean(p)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(m.h.Sum(nil)), nil
}

func goEnv(ctx context.Context, dir string) (map[string]string, error) {
	out, err := goCommand(ctx, dir, "env", "-json")
	if err != nil {
		return nil, err
	}
	var env map[string]string
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("go env: %w", err)
	}
	// It names a fresh temporary directory on every call; CC and the CGO_
	// variables it derives from stay in.
	delete(env, "GOGCCFLAGS")
	return env, nil
}

func goList(ctx context.Context, dir string) ([]listed, error) {
	out, err := goCommand(ctx, dir, "list", "-deps", "-test", "-json", ".")
	if err != nil {
		return nil, err
	}
	var pkgs []listed
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p listed
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

func goCommand(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second // a stop does not wait for a child that holds the output open
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// manifest hashes a sequence of inputs, each quoted so no two sequences
// collide.
type manifest struct {
	h    hash.Hash
	seen map[string]bool // directories already walked, by real path
}

func (m *manifest) add(kind, name, value string) {
	fmt.Fprintf(m.h, "%s\t%q\t%q\n", kind, name, value)
}

// packageDir adds a package directory's files. A dependency's are its source
// files, since its tests do not run. The target's are every file at its top
// level and its testdata tree, since its tests run there.
func (m *manifest) packageDir(dir string, target bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	kind := "dependency file"
	if target {
		kind = "package file"
	}
	for _, e := range entries {
		name := filepath.Join(dir, e.Name())
		info, err := os.Stat(name)
		switch {
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		case target && e.Name() == "testdata":
			err = m.tree("testdata", name)
		case err == nil && info.IsDir():
			continue
		case target || slices.Contains(sourceExt, filepath.Ext(e.Name())):
			err = m.tree(kind, name)
		default:
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// tree adds a path: a file by its mode and bytes, a directory by every
// entry under it, a symbolic link by its target and what it reaches, a
// missing path as missing, and any other file by its kind alone.
func (m *manifest) tree(kind, path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		m.add(kind, path, "missing")
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(path)
		if err != nil {
			return err
		}
		m.add(kind, path, "link to "+link)
		real, err := filepath.EvalSymlinks(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return m.tree(kind, real)
	case info.IsDir():
		if m.seen[path] {
			return nil
		}
		m.seen[path] = true
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		m.add(kind, path, "directory")
		for _, e := range entries {
			if err := m.tree(kind, filepath.Join(path, e.Name())); err != nil {
				return err
			}
		}
		return nil
	case info.Mode().IsRegular():
		sum, err := fileSum(path)
		if err != nil {
			return err
		}
		m.add(kind, path, info.Mode().String()+" "+sum)
		return nil
	default:
		m.add(kind, path, info.Mode().Type().String())
		return nil
	}
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// within reports whether path is root or lies under it.
func within(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
