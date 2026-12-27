package reuse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/chrisprijic/goracle/internal/tool"
)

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
	ImportPath, Dir string
	Standard        bool
	Module          *struct {
		Path, Version, GoMod string
		Replace              *struct{ Path, Version string }
	}
	Imports, GoFiles, CgoFiles                  []string
	EmbedFiles, TestEmbedFiles, XTestEmbedFiles []string
}

// Inputs is what a run of a package's tests can depend on, read before one
// starts. Two checkouts of a repository with the same files have the same
// Inputs.
type Inputs struct {
	// Digest covers everything but the environment: this executable, the Go
	// toolchain and its settings, the package's files and testdata tree, the
	// sources of every local package it and its tests import, the versions
	// of module-cache dependencies, go.mod, go.sum, go.work,
	// vendor/modules.txt, and each declared path. A path that does not exist
	// is an input too, so creating it changes the digest.
	Digest string
	// All names a package whose code can read any variable, so that every
	// variable counts. It is empty when only some do.
	All   string
	named map[string]bool // variables that count: the words in the strings of the tests' code, and what Ask adds
	repo  repository
}

// ReadInputs reads the inputs of the package in directory pkg (absolute).
// Each path in extra is a file or a directory tree that its tests read,
// absolute or relative to pkg.
//
// It reads files every time and keeps no memo, so a changed file is always
// seen, whatever its timestamps say.
func ReadInputs(ctx context.Context, pkg string, extra []string) (Inputs, error) {
	pkg, err := realDir(pkg)
	if err != nil {
		return Inputs{}, err
	}
	code, err := CodeIdentity()
	if err != nil {
		return Inputs{}, err
	}
	env, err := goEnv(ctx, pkg)
	if err != nil {
		return Inputs{}, err
	}
	pkgs, err := goList(ctx, pkg)
	if err != nil {
		return Inputs{}, err
	}
	in := Inputs{repo: repositoryOf(ctx, pkg)}
	if err := in.environment(pkgs); err != nil {
		return Inputs{}, err
	}
	m := manifest{repo: in.repo, seen: map[string]bool{}}
	m.add("format", "2", "")
	m.add("code", code, "")
	m.add("package", pkg, "")
	for _, k := range sortedKeys(env) {
		m.add("go env", k, env[k])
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
				return Inputs{}, err
			}
		}
	}
	if work := env["GOWORK"]; work != "" && work != "off" {
		for _, f := range []string{work, work + ".sum"} {
			if err := m.tree("workspace file", f); err != nil {
				return Inputs{}, err
			}
		}
	}
	for _, dir := range sortedKeys(dirs) {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return Inputs{}, err
		}
		if err := m.packageDir(dir, real == pkg); err != nil {
			return Inputs{}, err
		}
		embeds := slices.Clone(dirs[dir])
		slices.Sort(embeds)
		for _, f := range slices.Compact(embeds) {
			if err := m.tree("embedded file", filepath.Join(dir, f)); err != nil {
				return Inputs{}, err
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
			return Inputs{}, err
		}
	}
	in.Digest = m.sum()
	return in, nil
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
	cmd := tool.Command(ctx, dir, "go", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// manifest is a set of inputs, one quoted line each. It names the paths of
// the repository relative to its root.
type manifest struct {
	repo  repository
	lines []string
	seen  map[string]bool // directories already walked, by real path
}

// sum is the digest of the lines in their own order, which no checkout's
// location changes.
func (m *manifest) sum() string {
	slices.Sort(m.lines)
	return digest(strings.Join(m.lines, ""))
}

func (m *manifest) add(kind, name, value string) {
	m.lines = append(m.lines, fmt.Sprintf("%s\t%q\t%q\n", kind, m.repo.portable(name), m.repo.portable(value)))
}

// packageDir adds a package directory's files. A dependency's are its source
// files, since its tests do not run. The target's are every file at its top
// level and its testdata tree, since its tests run there. A linked worktree's
// .git file is not one: it names the worktree.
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
		case err == nil && info.IsDir(), e.Name() == ".git":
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
