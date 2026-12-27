// Package upstream fetches TanStack Oracles, which goracle ports, and
// compiles its agent skills into goracle's.
package upstream

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Commit is the TanStack Oracles commit that goracle is compared with and
// that its skills are compiled from. To move it, change it here, run
// go generate ./skills, and make the tests pass.
const Commit = "a554455eb75338eaf9d2fd482b9fdd1b1e9a0711"

const repository = "https://github.com/TanStack/oracles"

var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Checkout returns a checkout of upstream's gap check, skills and docs at
// ref, a commit or a branch. The folder's name is the commit, and it stays
// in the user's cache directory for later calls.
func Checkout(ctx context.Context, ref string) (string, error) {
	user, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root := filepath.Join(user, "goracle", "upstream")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if !commit.MatchString(ref) {
		out, err := git(ctx, root, "ls-remote", "--exit-code", repository, "refs/heads/"+ref)
		if err != nil {
			return "", err
		}
		ref, _, _ = strings.Cut(out, "\t")
	}
	dir := filepath.Join(root, ref)
	if _, err := os.Stat(dir); err == nil {
		return dir, unchanged(ctx, dir)
	}
	fetched, err := os.MkdirTemp(root, "fetch-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(fetched)
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"config", "core.autocrlf", "false"},
		{"remote", "add", "origin", repository},
		{"sparse-checkout", "set", "packages/oracles/oracle-gaps", "packages/oracles/skills", "packages/oracles/docs"},
		{"fetch", "--quiet", "--depth=1", "--filter=blob:none", "origin", ref},
		{"checkout", "--quiet", "FETCH_HEAD"},
	} {
		if _, err := git(ctx, fetched, args...); err != nil {
			return "", err
		}
	}
	if err := os.Rename(fetched, dir); err != nil {
		// Another call may have put it there first.
		if _, missing := os.Stat(dir); missing != nil {
			return "", errors.Join(err, missing)
		}
	}
	return dir, nil
}

var errChanged = errors.New("the checkout is not upstream's commit any more, so delete it")

// unchanged returns errChanged when a file was edited, added or removed in
// dir since its checkout.
func unchanged(ctx context.Context, dir string) error {
	changes, err := git(ctx, dir, "status", "--porcelain", "--untracked-files=all")
	if err != nil || changes != "" {
		return fmt.Errorf("%w: %s\n%s", errChanged, dir, cmp.Or(changes, fmt.Sprint(err)))
	}
	return nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	// Under a Git hook, GIT_DIR would point these at this repository. The
	// ceiling keeps git out of a repository around the cache.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", args[0], err, out)
	}
	return string(out), nil
}

// ForTest returns a checkout at Commit, or at the commit or branch that
// GORACLE_UPSTREAM names. Without one it skips the test, but fails it in CI
// or when GORACLE_UPSTREAM is set. A checkout that changed always fails it.
func ForTest(t testing.TB) string {
	t.Helper()
	dir, err := Checkout(t.Context(), cmp.Or(os.Getenv("GORACLE_UPSTREAM"), Commit))
	if errors.Is(err, errChanged) {
		t.Fatal(err)
	}
	if err != nil {
		SkipOutsideCI(t, err)
	}
	t.Logf("upstream at %s", filepath.Base(dir))
	return dir
}

// SkipOutsideCI ends a test that cannot compare with upstream because of err.
func SkipOutsideCI(t testing.TB, err error) {
	t.Helper()
	if os.Getenv("GORACLE_UPSTREAM") != "" || os.Getenv("CI") != "" {
		t.Fatal(err)
	}
	t.Skipf("not compared with upstream: %v", err)
}
