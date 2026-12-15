package bugsearch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fixture is an isolated upstream git repo, bench, keys folder and cache.
type fixture struct {
	t                            *testing.T
	upstream, bench, keys, cache string
	shas                         map[string]SHA
	extraEnv                     map[string]string
	commitCount                  int
}

func isolateGit(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "fixture", "GIT_AUTHOR_EMAIL": "fixture@invalid",
		"GIT_COMMITTER_NAME": "fixture", "GIT_COMMITTER_EMAIL": "fixture@invalid",
	} {
		t.Setenv(k, v)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	isolateGit(t)
	root := t.TempDir()
	f := &fixture{t: t, upstream: filepath.Join(root, "upstream"), bench: filepath.Join(root, "bench"),
		keys: filepath.Join(root, "keys"), cache: filepath.Join(root, "cache"), shas: map[string]SHA{}}
	t.Cleanup(func() { makeWritable(root) })
	f.git("init", "--quiet", "-b", "main", f.upstream)
	return f
}

func (f *fixture) git(args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = f.upstream
	if args[0] == "init" {
		cmd.Dir = ""
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(dir string, files map[string]string) {
	f.t.Helper()
	writeFiles(f.t, dir, files)
}

// writeFiles writes each named file under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// commit writes files in upstream, commits them with a fixed date, and names the sha.
func (f *fixture) commit(label string, files map[string]string) SHA {
	f.t.Helper()
	f.write(f.upstream, files)
	f.commitCount++
	date := fmt.Sprintf("2026-08-%02dT00:00:00Z", f.commitCount)
	f.t.Setenv("GIT_AUTHOR_DATE", date)
	f.t.Setenv("GIT_COMMITTER_DATE", date)
	f.git("add", "-A")
	f.git("commit", "--quiet", "--no-gpg-sign", "-m", label)
	sha := SHA(f.git("rev-parse", "HEAD"))
	f.shas[label] = sha
	return sha
}

func (f *fixture) manifest(name string, fields map[string]any) {
	f.t.Helper()
	m := map[string]any{"name": name, "url": f.upstream, "split": "train", "kind": "library",
		"area": "package quota", "hint": "go", "tsx": false, "setup": []string{}, "weak": []string{}, "contaminated": []string{}}
	for k, v := range fields {
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	data, _ := json.MarshalIndent(m, "", " ")
	f.write(filepath.Join(f.bench, name), map[string]string{"manifest.json": string(data)})
}

func (f *fixture) keyFile(name, text string) {
	f.write(filepath.Join(f.keys, name, "key"), map[string]string{"ANSWER-KEY.md": text})
}

func (f *fixture) repro(name, id, src string) {
	f.write(filepath.Join(f.keys, name, "key", "repro"), map[string]string{id: src})
}

// run runs a command line with this fixture's folders; it returns the code and both outputs.
func (f *fixture) run(args ...string) (int, string, string) {
	f.t.Helper()
	var out, errb bytes.Buffer
	argv := append(append([]string{}, args...), "--bench", f.bench, "--cache", f.cache, "--keys", f.keys)
	env := func(k string) string {
		if v, ok := f.extraEnv[k]; ok {
			return v
		}
		return os.Getenv(k)
	}
	code := Main(argv, &out, &errb, env)
	return code, out.String(), errb.String()
}

func (f *fixture) mustRun(want int, args ...string) string {
	f.t.Helper()
	code, out, errText := f.run(args...)
	if code != want {
		f.t.Fatalf("%v: exit %d, want %d\nstdout:\n%s\nstderr:\n%s", args, code, want, out, errText)
	}
	return out
}

func short(s SHA) string { return string(s)[:10] }

// quotaSource is the fixture library with each bug present or fixed.
func quotaSource(allowedFixed, clampFixed, absFixed bool) string {
	allowed, clamp, abs := "n >= 0", "return n", "return n"
	if allowedFixed {
		allowed = "n > 0"
	}
	if clampFixed {
		clamp = "return min(n, 10)"
	}
	if absFixed {
		abs = "if n < 0 {\n\t\treturn -n\n\t}\n\treturn n"
	}
	return fmt.Sprintf(`package quota

// Allowed admits positive counts.
func Allowed(n int) bool { return %s }

// Clamp caps n at ten.
func Clamp(n int) int {
	%s
}

// Abs is n without its sign.
func Abs(n int) int {
	%s
}
`, allowed, clamp, abs)
}

const fixtureGoMod = "module example.com/lib\n\ngo 1.23\n"

// libraryHistory commits: root, cutoff, the B1 fix, a docs commit, the B2 fix.
func (f *fixture) libraryHistory() {
	f.commit("root", map[string]string{"go.mod": fixtureGoMod, "quota/quota.go": quotaSource(false, false, false), ".gitignore": "GENERATED.txt\n"})
	f.commit("cutoff", map[string]string{"README.md": "# quota\n"})
	f.commit("fix-allowed", map[string]string{"quota/quota.go": quotaSource(true, false, false)})
	f.commit("docs", map[string]string{"README.md": "# quota\n\nA small library.\n"})
	f.commit("fix-clamp", map[string]string{"quota/quota.go": quotaSource(true, true, false)})
}

// livePatch writes the fix for Abs, still present upstream, as a git diff on HEAD.
func (f *fixture) livePatch(name, id string) {
	f.t.Helper()
	f.write(f.upstream, map[string]string{"quota/quota.go": quotaSource(true, true, true)})
	patch := f.git("diff")
	f.git("checkout", "--", "quota/quota.go")
	f.write(filepath.Join(f.keys, name, "live"), map[string]string{id + ".patch": patch + "\n"})
}

func goRepro(call, bad string) string {
	return fmt.Sprintf(`package main

import (
	"fmt"
	"os"
	"path/filepath"

	"example.com/lib/quota"
)

func main() {
	if _, err := os.Stat(filepath.Join(os.Args[1], "GENERATED.txt")); err != nil {
		fmt.Println("setup: the tree lacks GENERATED.txt")
		os.Exit(2)
	}
	if got := %s; %s {
		fmt.Println("BUG:", got)
		os.Exit(1)
	}
	fmt.Println("OK")
}
`, call, bad)
}

const quotaOracle = `package quota

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
)

var counts = gen.Integer(-20, 20)

var allowed = goracle.Property[int, goracle.Trace]{
	ID:        "allowed",
	Law:       goracle.Law{Statement: "Only positive counts are allowed.", Authority: "Allowed documentation", Limits: "Counts from -20 to 20."},
	Owns:      []string{"quota.go#Allowed"},
	Histories: goracle.Generated[int]{Arbitrary: counts, Runs: 40},
	Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}} },
	Driver: func(_ context.Context, n int, observe goracle.Observe) error {
		observe("allowed", Allowed(n))
		return nil
	},
	Check: goracle.Exact[int],
}

var clamp = goracle.Property[int, goracle.Trace]{
	ID:        "clamp",
	Law:       goracle.Law{Statement: "Clamp never exceeds ten.", Authority: "Clamp documentation", Limits: "Counts from -20 to 20."},
	Owns:      []string{"quota.go#Clamp"},
	Histories: goracle.Generated[int]{Arbitrary: counts, Runs: 40},
	Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "clamped", Value: min(n, 10)}} },
	Driver: func(_ context.Context, n int, observe goracle.Observe) error {
		observe("clamped", Clamp(n))
		return nil
	},
	Check: goracle.Exact[int],
}

func TestQuota(t *testing.T) {
	logRun(t)
	goracle.Run(t, allowed, clamp)
}
`

const quotaHelper = `package quota

import (
	"os"
	"testing"
)

// logRun appends a line per run to BUGSEARCH_FIXTURE_LOG, so a test can count runs.
func logRun(t *testing.T) {
	if p := os.Getenv("BUGSEARCH_FIXTURE_LOG"); p != "" {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.WriteString("run\n")
	}
}
`
