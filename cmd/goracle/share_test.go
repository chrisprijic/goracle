package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// shared is a package whose tests read NAMED, and whose code reads STARTED
// before they start. Only a mutant makes it read READ_BY_A_MUTANT, or give the path of
// its folder.
var shared = map[string]string{
	"p.go": `package p

import "os"

var started = os.Getenv("STARTED")

func Positive(n int) bool { return n > 0 }

func Below(n int) string {
	if n >= 5 {
		return folder()
	}
	return "below"
}

func Later(n int) bool {
	if n < 0 {
		return later()
	}
	return true
}

func folder() string {
	wd, _ := os.Getwd()
	return wd
}

func later() bool { return os.Getenv("READ_BY_"+"A_MUTANT") != "" }
`,
	"p_test.go": `package p

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestShared(t *testing.T) {
	os.Getenv("NAMED")
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "shared",
		Law:       goracle.Law{Statement: "Positive accepts 1 and not 0.", Authority: "test", Limits: "0 to 4."},
		Owns:      []string{"p.go"},
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1, 4}},
		Model: func(n int, _ goracle.Trace) goracle.Trace {
			return goracle.Trace{{Checkpoint: "positive", Value: n > 0}, {Checkpoint: "below", Value: "below"}, {Checkpoint: "later", Value: true}}
		},
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("positive", Positive(n))
			observe("below", Below(n))
			observe("later", Later(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
`,
}

// gitAt runs git in dir with fixed names and no user configuration.
func gitAt(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A second worktree and another session reuse the results of the first, and
// an audit finds each one right. A variable that the tests read is an input,
// and a mutant that alone reads one is not stored.
func TestCheckoutsShareResults(t *testing.T) {
	t.Parallel()
	repo, temp := module(t, shared), t.TempDir()
	first, second := filepath.Join(temp, "worktree-1"), filepath.Join(temp, "worktree-2")
	for _, args := range [][]string{
		{"init", "--quiet"}, {"add", "."}, {"commit", "--quiet", "--message=x"},
		{"worktree", "add", "--quiet", first}, {"worktree", "add", "--quiet", second},
	} {
		gitAt(t, repo, args...)
	}
	runs := 0
	check := func(dir string, env []string, flags ...string) report {
		t.Helper()
		runs++
		out := filepath.Join(temp, "out", strconv.Itoa(runs))
		env = append([]string{"GORACLE_GAPS_CACHE=" + filepath.Join(temp, "cache")}, env...)
		code, output := cli(t, env, append([]string{"gaps", "--package", dir, "--seed", "7", "--out", out}, flags...)...)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, output)
		}
		b, err := os.ReadFile(filepath.Join(out, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rep report
		if err := json.Unmarshal(b, &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	details := func(rep report, text string) (n int) {
		for _, row := range rep.Results {
			if strings.Contains(row.Detail, text) {
				n++
			}
		}
		return n
	}

	cold := check(first, nil)
	inFirst := details(cold, filepath.Base(first))
	if cold.Evidence.Reused != 0 || inFirst == 0 {
		t.Fatalf("the first run reused %d, and %d results name its folder", cold.Evidence.Reused, inFirst)
	}
	// The mutants that make Later read READ_BY_A_MUTANT.
	const unstored = 2
	want := cold.Evidence.Computed - unstored
	for _, tc := range []struct {
		name string
		dir  string
		env  []string
		want int
	}{
		{"the same worktree", first, nil, want},
		{"another worktree", second, nil, want},
		{"another session", second, []string{"CLAUDE_CODE_SESSION_ID=another"}, want},
		{"a variable the tests read", second, []string{"NAMED=set"}, 0},
		{"a variable read before they start", second, []string{"STARTED=set"}, 0},
	} {
		rep := check(tc.dir, tc.env)
		if rep.Evidence.Reused != tc.want {
			t.Errorf("%s: reused %d, want %d", tc.name, rep.Evidence.Reused, tc.want)
		}
		if tc.dir == second && (details(rep, filepath.Base(first)) != 0 || details(rep, filepath.Base(second)) != inFirst) {
			t.Errorf("%s: the results name another worktree's folder", tc.name)
		}
	}
	if ev := check(second, nil, "--audit-reuse", "1").Evidence; ev.Audited != want || len(ev.Differed) > 0 {
		t.Errorf("the audit judged %d again, want %d, and %v differed", ev.Audited, want, ev.Differed)
	}
}
