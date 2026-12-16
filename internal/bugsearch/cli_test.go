package bugsearch

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func runMain(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Main(args, &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

func TestMainUsageAndExitCodes(t *testing.T) {
	for _, c := range []struct {
		args       []string
		code       int
		out, errIn string
	}{
		{nil, 2, Help, ""},
		{[]string{"help"}, 0, Help, ""},
		{[]string{"--help"}, 0, Help, ""},
		{[]string{"verify", "-h"}, 0, Help, ""},
		{[]string{"bogus"}, 2, "", "unknown command \"bogus\"\n\nusage: goracle bug-search"},
		{[]string{"verify", "--force", "x"}, 1, "", "bug-search: unknown option --force for verify"},
		{[]string{"snapshot", "--force=yes", "x"}, 1, "", "bug-search: option --force takes no value"},
		{[]string{"snapshot", "-x"}, 1, "", "bug-search: unknown option -x for snapshot"},
		{[]string{"verify", "--bench"}, 1, "", "bug-search: option --bench needs a value"},
		{[]string{"verify"}, 1, "", "bug-search: verify takes repo names"},
		{[]string{"verify", "nope"}, 1, "", "bug-search: no bench folder: pass --bench DIR, such as packages/bug-search/bench"},
		{[]string{"verify", "nope", "--bench", "/nonexistent"}, 1, "", `bug-search: unknown repo "nope" (known: none)`},
	} {
		code, out, errText := runMain(c.args...)
		if code != c.code || out != c.out || !strings.Contains(errText, c.errIn) || (c.errIn == "" && errText != "") {
			t.Errorf("%v: exit %d stdout %q stderr %q", c.args, code, out, errText)
		}
	}
}

func TestParseArgsPositionalsAndValues(t *testing.T) {
	p, err := parseArgs("prefix", []string{"lib", "--seed=-3", "--oracle", "dir", "--quiet", "--", "--not-an-option"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.positional, []string{"lib", "--not-an-option"}) || p.values["seed"] != "-3" || p.values["oracle"] != "dir" || !p.set["quiet"] {
		t.Fatalf("%+v", p)
	}
	if seed, err := parseSeed("-3", true); err != nil || seed != 1<<64-3 {
		t.Fatalf("seed %d %v", seed, err)
	}
}

func TestEnvironmentKnobsAreParsedAtTheBoundary(t *testing.T) {
	env := func(vals map[string]string) Env { return func(k string) string { return vals[k] } }
	if k, err := KnobsFromEnv(env(nil)); err != nil || k.JudgeParallel != 6 || k.ReproProcs < 1<<40 {
		t.Fatalf("%+v %v", k, err)
	}
	for _, bad := range []string{"0", "1.5", " 2", "x"} {
		if _, err := KnobsFromEnv(env(map[string]string{"BUG_SEARCH_REPRO_PROCS": bad})); err == nil {
			t.Errorf("BUG_SEARCH_REPRO_PROCS=%q accepted", bad)
		}
	}
	if dir, _ := CacheDir("", env(map[string]string{"HOME": "/h", "XDG_CACHE_HOME": "/x"})); dir != "/x/bug-search" {
		t.Fatal(dir)
	}
	if dir, _ := CacheDir("", env(map[string]string{"HOME": "/h", "BUG_SEARCH_CACHE": "/c"})); dir != "/c" {
		t.Fatal(dir)
	}
	if dir, _ := KeysDir("", env(map[string]string{"HOME": "/h"})); dir != "/h/.local/share/bug-search/keys" {
		t.Fatal(dir)
	}
	if s, err := setupTimeoutSec(&Repo{}, env(map[string]string{"BUG_SEARCH_SETUP_TIMEOUT_SEC": "-1"})); err == nil {
		t.Fatalf("negative setup limit accepted: %v", s)
	}
	if s, _ := setupTimeoutSec(&Repo{Manifest: Manifest{SetupTimeoutSec: 3}}, env(map[string]string{"BUG_SEARCH_SETUP_TIMEOUT_SEC": "7"})); s != 3 {
		t.Fatal(s)
	}
	fw, err := FrameworkDir(t.Context(), env(nil))
	if err != nil {
		t.Fatalf("framework %q %v", fw, err)
	}
	mod, err := os.ReadFile(filepath.Join(fw, "go.mod"))
	if err != nil || !bytes.HasPrefix(mod, []byte("module github.com/chrisprijic/goracle\n")) {
		t.Fatalf("wrong framework at %q: %s (%v)", fw, mod, err)
	}
	// go matches go.work use paths against resolved directories, so a
	// framework reached through a symlink resolves to its real folder.
	link := filepath.Join(t.TempDir(), "fw")
	if err := os.Symlink(fw, link); err != nil {
		t.Fatal(err)
	}
	if got, err := FrameworkDir(t.Context(), env(map[string]string{"BUG_SEARCH_FRAMEWORK": link})); err != nil || got != fw {
		t.Fatalf("framework through a symlink: %q %v, want %q", got, err, fw)
	}
	if _, err := FrameworkDir(t.Context(), env(map[string]string{"BUG_SEARCH_FRAMEWORK": t.TempDir()})); err == nil || !strings.Contains(err.Error(), "has no go.mod") {
		t.Fatalf("framework without go.mod: %v", err)
	}
}

func TestPnpmInstallThatNeverExits(t *testing.T) {
	for cmd, want := range map[string]bool{
		"pnpm install --frozen-lockfile": true,
		"pnpm i":                         true,
		"pnpm -C 'a dir' install":        true,
		"pnpm --filter x install":        true,
		"pnpm run install":               false,
		"pnpm install && echo done":      false,
		`pnpm install "--x=a;b"`:         true,
		"npm install":                    false,
		"pnpm install $(cat flags)":      false,
		"PNPM=1 pnpm install":            false,
	} {
		if isPnpmInstall(cmd) != want {
			t.Errorf("%q: want %v", cmd, want)
		}
	}
	start := time.Unix(100, 500_000_000)
	at := func(s int64) *time.Time { v := time.Unix(s, 0); return &v }
	if !markerWritten(nil, at(100), start) || markerWritten(at(100), at(100), start) || markerWritten(nil, at(99), start) || markerWritten(nil, nil, start) {
		t.Fatal("markerWritten")
	}
}

// Each limit leaves a busy machine a second or more of room.
func TestRunCaptureKillsTheWholeGroup(t *testing.T) {
	ctx := t.Context()
	pidFile := filepath.Join(t.TempDir(), "pid")
	start := time.Now()
	r, err := runCapture(ctx, "sh", []string{"-c", "sleep 30 & echo $! > " + pidFile + "; echo started; wait"}, RunOptions{Timeout: 2 * time.Second})
	if err != nil || !r.TimedOut || r.Code != -9 || r.Stdout != "started\n" || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v %v after %s", r, err, time.Since(start))
	}
	waitGone(t, pidFile)
	r, _ = runCapture(ctx, "sh", []string{"-c", "while true; do echo noise; sleep 0.05; done"}, RunOptions{Idle: 300 * time.Millisecond, Progress: func(string) bool { return false }})
	if !r.TimedOut {
		t.Fatal("output alone kept a stalled command alive")
	}
	r, _ = runCapture(ctx, "sh", []string{"-c", "for i in 1 2 3 4 5 6 7 8; do echo tick; sleep 0.25; done; exit 3"}, RunOptions{Idle: time.Second, Progress: func(l string) bool { return l == "tick" }})
	if r.TimedOut || r.Code != 3 {
		t.Fatalf("progress did not keep the command alive: %+v", r)
	}
	if r, err := runCapture(ctx, "/nonexistent/binary", nil, RunOptions{}); err != nil || r.Code != 127 {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := runCapture(ctx, "sh", []string{"-c", "kill -TERM $$"}, RunOptions{}); err != nil || r.Code != -15 {
		t.Fatalf("signal code %+v %v", r, err)
	}
}

func TestDepsPlanLinksWorkspacePackagesIntoTheTree(t *testing.T) {
	deps := SnapshotDeps{
		Folders:   []string{"node_modules", "packages/a/node_modules", "gone/node_modules"},
		Workspace: [][2]string{{"node_modules/@s/a", "packages/a"}, {"node_modules/self", "."}},
	}
	list := map[string][]string{"node_modules": {"@s", "dep", "self"}, "node_modules/@s": {"a", "b"}}
	plan := depsPlan(deps, func(d string) []string { return list[d] }, func(d string) bool { return d != "gone" })
	want := DepsPlan{
		Folders: []string{"node_modules", "packages/a/node_modules"},
		Whole:   []string{"packages/a/node_modules"},
		Dirs:    []string{"node_modules", "node_modules/@s"},
		Links:   []string{"node_modules/dep", "node_modules/@s/b"},
		Local:   [][2]string{{"node_modules/self", ".."}, {"node_modules/@s/a", "../../packages/a"}},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("%+v\nwant %+v", plan, want)
	}
}
