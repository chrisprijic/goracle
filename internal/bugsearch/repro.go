package bugsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A repro is <keyReproDir>/<ID>.go or <ID>.mjs and takes the tree under test
// as its one argument, from its own directory. It exits 1 when the bug is
// present (printing BUG: ...), 0 when absent (OK: ...), 2 on a setup error.
//
//   - <ID>.go is package main, built inside the tree's module through a build
//     overlay (the tree stays read-only), so it imports the tree's packages
//     by their module path. A build failure is a crash (2).
//   - <ID>.mjs is the upstream dataset's form: node [--import <snap>/
//     node_modules/tsx/dist/esm/index.mjs] --expose-gc <ID>.mjs <root>.

// ExitStatus is a repro's exit: a code (a signal is minus its number) or a timeout.
type ExitStatus struct {
	Code     int
	TimedOut bool
}

func (e ExitStatus) String() string {
	if e.TimedOut {
		return "T"
	}
	return fmt.Sprint(e.Code)
}

// repr is Python's repr of the status, as the verify report prints a pair.
func (e ExitStatus) repr() string {
	if e.TimedOut {
		return "'T'"
	}
	return e.String()
}

func (e ExitStatus) is(code int) bool { return !e.TimedOut && e.Code == code }

// reproKinds lists repro extensions in lookup order.
var reproKinds = []string{".go", ".mjs"}

// reproFile is the bug's repro, or "" when there is none.
func reproFile(dir string, id BugID) string {
	for _, ext := range reproKinds {
		if p := filepath.Join(dir, string(id)+ext); exists(p) {
			return p
		}
	}
	return ""
}

func missingRepro(dir string, id BugID) string {
	return filepath.Join(dir, string(id)) + ".{" + strings.Join(trimDots(reproKinds), ",") + "}"
}

func trimDots(exts []string) []string {
	out := make([]string, len(exts))
	for i, e := range exts {
		out[i] = strings.TrimPrefix(e, ".")
	}
	return out
}

// classifyExit: an exit 1 with nothing on stdout and an Error on stderr is a crash (2).
func classifyExit(r RunResult) ExitStatus {
	if r.TimedOut {
		return ExitStatus{TimedOut: true}
	}
	if r.Code == 1 && pyStrip(r.Stdout) == "" && strings.Contains(r.Stderr, "Error") {
		return ExitStatus{Code: 2}
	}
	return ExitStatus{Code: r.Code}
}

// ReproRunner runs one repro against one tree. Its error is ctx's cause
// when ctx ends first.
type ReproRunner func(ctx context.Context, repo *Repo, repro, root string) (ExitStatus, error)

// reproEnv drops what a tool injected (NODE_OPTIONS, VITEST*, GORACLE_*) and
// sets TMPDIR to a folder under the cache.
func reproEnv(tmpDir string) []string {
	return environ(func(name string) bool {
		return name == "NODE_OPTIONS" || strings.HasPrefix(name, "VITEST") || strings.HasPrefix(name, "GORACLE_")
	}, "TMPDIR="+tmpDir)
}

// NewReproRunner runs repros with timeout, their TMPDIR under tmpDir.
func NewReproRunner(timeout time.Duration, nodeBin, tmpDir string) (ReproRunner, error) {
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	env := reproEnv(tmpDir)
	return func(ctx context.Context, repo *Repo, repro, root string) (ExitStatus, error) {
		name, args := nodeBin, []string{"--expose-gc", filepath.Base(repro), root}
		if filepath.Ext(repro) == ".mjs" {
			if repo.TSX {
				args = append([]string{"--import", filepath.Join(repo.Snap, "node_modules", "tsx", "dist", "esm", "index.mjs")}, args...)
			}
		} else {
			work, err := os.MkdirTemp(tmpDir, "go-repro-")
			if err != nil {
				return ExitStatus{}, err
			}
			defer os.RemoveAll(work)
			bin, failed, err := buildGoRepro(ctx, repro, root, work, env)
			if err != nil {
				return ExitStatus{}, err
			}
			if failed != nil {
				return *failed, nil
			}
			name, args = bin, []string{root}
		}
		r, err := runCapture(ctx, name, args, RunOptions{Dir: filepath.Dir(repro), Env: env, Timeout: timeout})
		if err != nil {
			return ExitStatus{}, err
		}
		return classifyExit(r), nil
	}, nil
}

// buildGoRepro compiles a Go repro in work as a main package inside root's
// module. failed is the repro's status when the build fails: a crash (an API
// the tree lacks) or a timeout.
func buildGoRepro(ctx context.Context, repro, root, work string, env []string) (bin string, failed *ExitStatus, err error) {
	src, err := filepath.Abs(repro)
	if err != nil {
		return "", nil, err
	}
	// The go command names files by the real path of its directory.
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", nil, err
	}
	pkg := "zz_bugsearch_repro/" + strings.TrimSuffix(filepath.Base(repro), ".go")
	replace := map[string]string{filepath.Join(root, pkg, "main.go"): src}
	if !exists(filepath.Join(root, "go.mod")) {
		toolchain, err := toolchainGo(ctx, work)
		if err != nil {
			return "", nil, err
		}
		mod := filepath.Join(work, "go.mod")
		if err := os.WriteFile(mod, []byte("module bugsearchrepro\n\ngo "+toolchain+"\n"), 0o644); err != nil {
			return "", nil, err
		}
		replace[filepath.Join(root, "go.mod")] = mod
	}
	overlay, _ := json.Marshal(map[string]any{"Replace": replace})
	if err := os.WriteFile(filepath.Join(work, "overlay.json"), overlay, 0o644); err != nil {
		return "", nil, err
	}
	bin = filepath.Join(work, "repro")
	r, err := runCapture(ctx, "go", []string{"build", "-overlay", filepath.Join(work, "overlay.json"), "-o", bin, "./" + pkg},
		RunOptions{Dir: root, Env: slices.Concat(env, []string{"GOWORK=off"}), Timeout: ReproBuildTimeout})
	if err != nil {
		return "", nil, err
	}
	if r.Code != 0 {
		status := classifyExit(r)
		if !status.TimedOut {
			status = ExitStatus{Code: 2}
		}
		return "", &status, nil
	}
	return bin, nil, nil
}
