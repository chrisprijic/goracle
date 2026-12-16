package bugsearch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMain doubles as a fake claude, so no test calls a model, and as the
// runner itself for tests that need a process of their own. Every command
// refuses on a system without flock, so no test runs there.
func TestMain(m *testing.M) {
	if os.Getenv("BUGSEARCH_FAKE_CLAUDE") != "" {
		os.Exit(fakeClaude(os.Args[1:]))
	}
	if os.Getenv("BUGSEARCH_MAIN") != "" {
		os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
	}
	if errPlatform != nil {
		fmt.Println("skipping every test:", errPlatform)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeClaude answers each entry with its one candidate, or "none" for the
// classes in BUGSEARCH_FAKE_NONE, and counts its calls in BUGSEARCH_FAKE_LOG.
func fakeClaude(args []string) int {
	if len(args) < 2 || args[0] != "-p" || !slices.Contains(args, "haiku") {
		fmt.Fprintln(os.Stderr, "unexpected arguments", args)
		return 2
	}
	prompt := args[1]
	in := prompt[len("Read "):strings.Index(prompt, ". For each")]
	out := prompt[strings.Index(prompt, "Write ")+len("Write ") : strings.Index(prompt, " as a JSON object")]
	data, err := os.ReadFile(in)
	if err != nil {
		return 2
	}
	var entries []JudgeEntry
	if json.Unmarshal(data, &entries) != nil {
		return 2
	}
	answer := map[string]string{}
	for _, e := range entries {
		for c := range e.Candidates {
			answer[e.ID] = c
			if strings.Contains(os.Getenv("BUGSEARCH_FAKE_NONE"), c) {
				answer[e.ID] = "none"
			}
		}
	}
	text, _ := json.Marshal(answer)
	if log := os.Getenv("BUGSEARCH_FAKE_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		fmt.Fprintln(f, len(entries))
		f.Close()
	}
	if os.WriteFile(out, text, 0o644) != nil {
		return 2
	}
	fmt.Println(len(entries))
	return 0
}

func installFakeClaude(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexec env BUGSEARCH_FAKE_CLAUDE=1 '%s' \"$@\"\n", self)
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(dir, "calls")
	t.Setenv("BUGSEARCH_FAKE_LOG", log)
	return log
}

// oracleDir writes the oracle folder: the oracle file and a helper beside it.
func oracleDir(t *testing.T) string {
	dir := t.TempDir()
	for name, text := range map[string]string{"quota/quota_oracle_test.go": quotaOracle, "quota/helpers_test.go": quotaHelper, "NOTES.md": "not Go\n"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func lineCount(t *testing.T, path string) int {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

func TestPrefixCatchesBugsByStableFlips(t *testing.T) {
	f, _ := libFixture(t)
	oracle := oracleDir(t)
	runs := filepath.Join(t.TempDir(), "runs")
	t.Setenv("BUGSEARCH_FIXTURE_LOG", runs)
	key, err := ReadKey(filepath.Join(f.keys, "lib", "key", "ANSWER-KEY.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"B1\tCAUGHT\tflips=1 judged=0/0 not_on_snapshot=0 still_fail_on_fix=1\t" + key.Lines["B1"],
		"B2\tCAUGHT\tflips=1 judged=0/0 not_on_snapshot=0 still_fail_on_fix=0\t" + key.Lines["B2"],
		"B3\tmissed\tflips=0 judged=0/0 not_on_snapshot=0 still_fail_on_fix=0\t" + key.Lines["B3"],
		"B5\tCAUGHT\tflips=1 judged=0/0 not_on_snapshot=0 still_fail_on_fix=1\t" + key.Lines["B5"],
		"oracle catches 3/4 bugs (stable flips, unjudged)",
		"caught B1,B2,B5",
		"unusable B4: no fix sha found in the key line",
	}, "\n") + "\n"
	if out := f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "none"); out != want {
		t.Fatalf("prefix:\n%s\nwant:\n%s", out, want)
	}
	ran := lineCount(t, runs)
	if ran == 0 {
		t.Fatal("the oracle never ran")
	}
	if out := f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "none"); out != want {
		t.Fatalf("cached prefix:\n%s", out)
	}
	if again := lineCount(t, runs); again != ran {
		t.Fatalf("the same command ran the oracle again: %d runs, then %d", ran, again)
	}
	if err := os.WriteFile(filepath.Join(oracle, "quota", "helpers_test.go"), []byte(quotaHelper+"\n// edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "none", "--quiet")
	if lineCount(t, runs) == ran {
		t.Fatal("an edited helper beside the oracle file did not run again")
	}
	placebo := f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "none", "--placebo", "--quiet")
	wantPlacebo := "placebo: bugs that flip without their fix: - (from 3 pairs, 0 of which couldn't run; 1 skipped: fix^ is another bug's fix; 0 without fix^^: fix^ is a root commit)"
	if !strings.Contains(placebo, wantPlacebo+"\n") || strings.Contains(placebo, "CAUGHT") {
		t.Fatalf("placebo:\n%s", placebo)
	}
}

func TestPrefixJudgeModes(t *testing.T) {
	f, _ := libFixture(t)
	oracle := oracleDir(t)
	calls := installFakeClaude(t)
	cacheOnly := f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "cache-only", "--quiet")
	if cacheOnly != "oracle catches 0/4 bugs (judge-confirmed stable flips, 3 unanswered)\ncaught -\nunusable B4: no fix sha found in the key line\n" {
		t.Fatalf("cache-only before any verdict:\n%s", cacheOnly)
	}
	t.Setenv("BUGSEARCH_FAKE_NONE", "B5")
	judged := f.mustRun(0, "prefix", "lib", "--oracle", oracle)
	for _, want := range []string{"B1\tCAUGHT\tflips=1 judged=1/1 ", "B5\tmissed\tflips=1 judged=0/1 ", "oracle catches 2/4 bugs (judge-confirmed stable flips, 0 unanswered)\ncaught B1,B2\n"} {
		if !strings.Contains(judged, want) {
			t.Fatalf("claude judge: missing %q in\n%s", want, judged)
		}
	}
	if lineCount(t, calls) == 0 {
		t.Fatal("the judge was never called")
	}
	called := lineCount(t, calls)
	if again := f.mustRun(0, "prefix", "lib", "--oracle", oracle, "--judge", "cache-only"); again != judged {
		t.Fatalf("cache-only after the judge answered:\n%s\nwant:\n%s", again, judged)
	}
	f.mustRun(0, "prefix", "lib", "--oracle", oracle)
	if lineCount(t, calls) != called {
		t.Fatal("the judge was asked again about requests it had answered")
	}
	leftovers, _ := filepath.Glob(filepath.Join(f.cache, "prefix", "judge", "lib", "judge-answer-*"))
	runsLeft, _ := os.ReadDir(filepath.Join(f.cache, "prefix", "judge", "lib", "runs"))
	staged, _ := os.ReadDir(filepath.Join(f.cache, "prefix", "staged"))
	if len(leftovers)+len(runsLeft)+len(staged) != 0 {
		t.Fatalf("left behind: %v %v %v", leftovers, runsLeft, staged)
	}
}

func TestPrefixRefusesBeforeRunning(t *testing.T) {
	f, _ := libFixture(t)
	oracle := oracleDir(t)
	f.manifest("held", map[string]any{"cutoff": f.shas["cutoff"], "split": "test"})
	jsOnly := t.TempDir()
	if err := os.WriteFile(filepath.Join(jsOnly, "a.oracle.property.test.ts"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"prefix", "held", "--oracle", oracle, "--quiet"}, "--quiet is for train repos only (this repo is test)"},
		{[]string{"prefix", "lib"}, "prefix takes one repo name and --oracle DIR"},
		{[]string{"prefix", "lib", "held", "--oracle", oracle}, "prefix takes one repo name and --oracle DIR"},
		{[]string{"prefix", "lib", "--oracle", oracle, "--seed", "1.5"}, "--seed must be a 64-bit integer, got 1.5"},
		{[]string{"prefix", "lib", "--oracle", oracle, "--timeout-s", "0"}, "--timeout-s must be a positive number, got 0"},
		{[]string{"prefix", "lib", "--oracle", oracle, "--judge", "gpt"}, "--judge must be claude, cache-only or none, got gpt"},
		{[]string{"prefix", "lib", "--oracle", oracle, "--seed", "-1x"}, "option --seed needs a value"},
		{[]string{"prefix", "lib", "--oracle", jsOnly}, "no *_oracle_test.go file under " + jsOnly + " (its JavaScript oracle files need the upstream vitest runner)"},
		{[]string{"prefix", "held", "--oracle", oracle}, "held: its snapshot is not finished; run: goracle bug-search snapshot held"},
	} {
		code, out, errText := f.run(c.args...)
		if code != 1 || out != "" || !strings.Contains(errText, "bug-search: "+c.want) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.args, code, out, errText)
		}
	}
	if _, err := os.Stat(filepath.Join(f.cache, "prefix")); !os.IsNotExist(err) {
		t.Fatalf("a refused prefix wrote under the cache: %v", err)
	}
	f.extraEnv = map[string]string{"AR_JUDGE_PARALLEL": "0"}
	if code, _, errText := f.run("prefix", "lib", "--oracle", oracle); code != 1 || !strings.Contains(errText, "AR_JUDGE_PARALLEL must be a positive integer") {
		t.Fatalf("exit %d: %s", code, errText)
	}
}
