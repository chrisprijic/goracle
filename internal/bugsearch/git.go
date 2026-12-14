package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LiveRef holds the live fix commits: the benchmark's own ref, never a branch.
const LiveRef = "refs/bug-search/live"

// liveIdentity is every live commit's author, committer and date
// (2026-11-14T00:00:00Z). Changing it changes every live sha.
var liveIdentity = []string{
	"GIT_AUTHOR_NAME=bug-search", "GIT_AUTHOR_EMAIL=bug-search@invalid", "GIT_AUTHOR_DATE=1794614400 +0000",
	"GIT_COMMITTER_NAME=bug-search", "GIT_COMMITTER_EMAIL=bug-search@invalid", "GIT_COMMITTER_DATE=1794614400 +0000",
}

// livePinned sets the clone's own config that could change a live sha to git's defaults.
var livePinned = []string{"-c", "apply.whitespace=nowarn", "-c", "apply.ignoreWhitespace=no", "-c", "i18n.commitEncoding=UTF-8"}

func git(dir string, args ...string) RunResult {
	return runCapture("git", append([]string{"-C", dir}, args...), RunOptions{})
}

func must(what string, r RunResult) (string, error) {
	if r.Code != 0 {
		return "", fmt.Errorf("%s failed: %s", what, strings.TrimSpace(r.Stderr))
	}
	return r.Stdout, nil
}

// revParse is the full sha rev names, or "" when it names no commit.
func revParse(full, rev string) SHA {
	return SHA(strings.TrimSpace(git(full, "rev-parse", "--verify", "--quiet", rev+"^{commit}").Stdout))
}

// revList is every commit oldest first: HEAD's history, origin's branches
// when remotes is set, and the live chain when the clone has it.
func revList(full string, remotes bool) ([]SHA, error) {
	args := []string{"rev-list", "--topo-order", "--reverse", "HEAD"}
	if remotes {
		args = append(args, "--remotes=origin")
	}
	if revParse(full, LiveRef) != "" {
		args = append(args, LiveRef)
	}
	out, err := must("git rev-list in "+full, git(full, args...))
	if err != nil {
		return nil, err
	}
	var shas []SHA
	for _, f := range strings.Fields(out) {
		shas = append(shas, SHA(f))
	}
	return shas, nil
}

func fetchOrigin(full string) error {
	_, err := must("git fetch in "+full, git(full, "fetch", "--quiet", "origin"))
	return err
}

// archiveInto extracts sha's tree into dir through a tar file beside it.
func archiveInto(full string, sha SHA, dir string) error {
	tarFile := dir + ".archive.tar"
	defer os.Remove(tarFile)
	if _, err := must("git archive "+string(sha), git(full, "archive", "--format=tar", "-o", tarFile, string(sha))); err != nil {
		return err
	}
	_, err := must("tar for "+string(sha), runCapture("tar", []string{"-x", "-f", tarFile, "-C", dir}, RunOptions{}))
	return err
}

func isolatedGitEnv(set ...string) []string {
	return environ(func(name string) bool { return strings.HasPrefix(name, "GIT_") },
		append([]string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}, set...)...)
}

func liveGit(full string, env []string, args ...string) (string, error) {
	r := runCapture("git", append(append([]string{"-C", full}, livePinned...), args...), RunOptions{Env: env})
	if r.Code != 0 {
		msg := r.Stderr
		if msg == "" {
			msg = r.Stdout
		}
		return "", fmt.Errorf("git %s failed in %s: %s", strings.Join(args, " "), full, strings.TrimSpace(msg))
	}
	return strings.TrimSpace(r.Stdout), nil
}

// clearLive removes the live ref when the clone has it; it writes nothing otherwise.
func clearLive(full string) error {
	env := isolatedGitEnv()
	if runCapture("git", []string{"-C", full, "rev-parse", "--verify", "--quiet", LiveRef}, RunOptions{Env: env}).Code != 0 {
		return nil
	}
	_, err := liveGit(full, env, "update-ref", "-d", LiveRef)
	return err
}

// buildLive applies the live patches as a chain of commits on the base and
// points LiveRef at the last. A rebuild gives the same shas.
func buildLive(full string, live *LiveFixes) error {
	if len(live.Patches) == 0 {
		return clearLive(full)
	}
	scratch, err := os.MkdirTemp(filepath.Dir(full), ".live-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	env := isolatedGitEnv(append([]string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}, liveIdentity...)...)
	parent, err := liveGit(full, env, "rev-parse", "--verify", "--quiet", string(live.Base)+"^{commit}")
	if err != nil {
		return fmt.Errorf("live base %s is not in %s", live.Base, full)
	}
	for _, p := range live.Patches {
		file, err := filepath.Abs(p.File)
		if err != nil {
			return err
		}
		if _, err := liveGit(full, env, "read-tree", parent); err != nil {
			return err
		}
		if _, err := liveGit(full, env, "apply", "--cached", file); err != nil {
			return fmt.Errorf("live patch %s (%s) does not apply on %s: %w", p.ID, file, parent, err)
		}
		tree, err := liveGit(full, env, "write-tree")
		if err != nil {
			return err
		}
		if parent, err = liveGit(full, env, "commit-tree", "--no-gpg-sign", tree, "-p", parent, "-m", "live fix "+string(p.ID)); err != nil {
			return err
		}
	}
	_, err = liveGit(full, env, "update-ref", LiveRef, parent)
	return err
}
