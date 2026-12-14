package bugsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

const (
	// JudgeBatch is the number of entries per judge call.
	JudgeBatch = 12
	// JudgeTimeout bounds one judge call.
	JudgeTimeout = 600 * time.Second
	// JudgeAttempts is the first try and one retry.
	JudgeAttempts = 2
	// ReproTimeout bounds one repro run.
	ReproTimeout = 20 * time.Second
	// ReproBuildTimeout bounds compiling one Go repro against one tree.
	ReproBuildTimeout = 300 * time.Second
)

// Env reads one environment variable; "" means unset.
type Env func(string) string

// Knobs are the environment's tuning values.
type Knobs struct {
	// ReproProcs caps repro processes (BUG_SEARCH_REPRO_PROCS); no cap when unset.
	ReproProcs int
	// JudgeParallel is the judge batches at once (AR_JUDGE_PARALLEL, 6).
	JudgeParallel int
}

var digits = regexp.MustCompile(`^[0-9]+$`)

func positiveInt(env Env, name string, fallback int) (int, error) {
	v := env(name)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if !digits.MatchString(v) || err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a positive integer written in digits, at most %d, got %q", name, math.MaxInt, v)
	}
	return n, nil
}

// KnobsFromEnv parses the knobs at the environment boundary.
func KnobsFromEnv(env Env) (Knobs, error) {
	procs, err := positiveInt(env, "BUG_SEARCH_REPRO_PROCS", math.MaxInt)
	if err != nil {
		return Knobs{}, err
	}
	judges, err := positiveInt(env, "AR_JUDGE_PARALLEL", 6)
	return Knobs{ReproProcs: procs, JudgeParallel: judges}, err
}

func home(env Env) string {
	if h := env("HOME"); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}

func firstSet(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// CacheDir is --cache, else BUG_SEARCH_CACHE, else $XDG_CACHE_HOME/bug-search, else ~/.cache/bug-search.
func CacheDir(explicit string, env Env) (string, error) {
	fallback := filepath.Join(home(env), ".cache", "bug-search")
	if x := env("XDG_CACHE_HOME"); x != "" {
		fallback = filepath.Join(x, "bug-search")
	}
	return filepath.Abs(firstSet(explicit, env("BUG_SEARCH_CACHE"), fallback))
}

// KeysDir is --keys, else BUG_SEARCH_KEYS, else ~/.local/share/bug-search/keys.
func KeysDir(explicit string, env Env) (string, error) {
	return filepath.Abs(firstSet(explicit, env("BUG_SEARCH_KEYS"), filepath.Join(home(env), ".local", "share", "bug-search", "keys")))
}

// BenchDir is --bench, else the bench folder of the goracle module this
// binary was built from, as upstream defaults to its package's own folder.
func BenchDir(ctx context.Context, explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	dir, err := moduleDir(ctx)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "bench"), nil
}

// FrameworkDir is the goracle module that oracle files load:
// BUG_SEARCH_FRAMEWORK, else the module this binary was built from.
func FrameworkDir(ctx context.Context, env Env) (string, error) {
	dir := env("BUG_SEARCH_FRAMEWORK")
	if dir == "" {
		var err error
		if dir, err = moduleDir(ctx); err != nil {
			return "", err
		}
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir, err = filepath.EvalSymlinks(abs)
	}
	if err != nil || !exists(filepath.Join(dir, "go.mod")) {
		return "", fmt.Errorf("BUG_SEARCH_FRAMEWORK: %s has no go.mod", abs)
	}
	return dir, nil
}

// moduleDir is the goracle module this binary was built from.
func moduleDir(ctx context.Context) (string, error) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", errors.New("cannot locate the goracle module: the binary records no build information; set BUG_SEARCH_FRAMEWORK and pass --bench")
	}
	_, file, _, _ := runtime.Caller(0)
	return locateModule(ctx, filepath.Join(filepath.Dir(file), "..", ".."), info.Main.Path, info.Main.Version)
}

// locateModule is source when it holds the module at path, else that
// module's release version in the module cache, downloaded when missing.
// A build with -trimpath records no source folder, and the folder of an
// installed binary may since have been removed.
func locateModule(ctx context.Context, source, path, version string) (string, error) {
	if filepath.IsAbs(source) {
		if mod, err := os.ReadFile(filepath.Join(source, "go.mod")); err == nil {
			if m := moduleDirective.FindSubmatch(mod); m != nil && string(m[1]) == path {
				return source, nil
			}
		}
	}
	if version == "" || version == "(devel)" {
		return "", fmt.Errorf("cannot locate the goracle module: the binary's source folder is gone and it names no release of %s; set BUG_SEARCH_FRAMEWORK and pass --bench", path)
	}
	r, err := runCapture(ctx, "go", []string{"mod", "download", "-json", path + "@" + version},
		RunOptions{Dir: os.TempDir(), Env: environ(nil, "GOWORK=off")})
	if err != nil {
		return "", err
	}
	var got struct{ Dir, Error string }
	if json.Unmarshal([]byte(r.Stdout), &got) != nil || got.Dir == "" {
		return "", fmt.Errorf("cannot locate the goracle module: go mod download %s@%s failed: %s; set BUG_SEARCH_FRAMEWORK and pass --bench",
			path, version, firstSet(got.Error, strings.TrimSpace(r.Stderr)))
	}
	return got.Dir, nil
}
