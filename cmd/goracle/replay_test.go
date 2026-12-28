package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The spend module fails in five tests. TestCases prints a Rerun and a
// Saved line under the prefix SHOP, TestSpending a Replay line for the ID
// team/spending, TestSuite a Rerun line for a unit nested in a user suite
// beside a sibling that a loose pattern would also select, TestSeeds one for
// a fixed seed beside longer names, and TestRefuse a custom unit's Rerun
// line, which selects its declaration. The Run calls of TestCases,
// TestSpending and TestRefuse are in spendRuns, which a_test.go holds until
// they move to b_test.go. TestWait skips, or with SPEND_WAIT set never
// finishes.
const (
	spendGo    = "package spend\n\n// Allowed admits a positive request.\nfunc Allowed(n int) bool { return n >= 0 }\n"
	spendTests = `package spend

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle"
)

var amounts = gen.Integer(0, 3)

func admits(id string, histories goracle.Histories[int]) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        id,
		Law:       goracle.Law{Statement: "Only a positive request is admitted.", Authority: "Allowed documentation", Limits: "Requests from 0 to 5."},
		Owns:      []string{"spend.go#Allowed"},
		Histories: histories,
		Label:     func(n int) string { return fmt.Sprint(n) },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	}
}

func TestCases(t *testing.T) { cases(t) }

func TestSpending(t *testing.T) { spending(t) }

func TestSuite(t *testing.T) {
	t.Run("user suite", func(t *testing.T) {
		p := admits("prop/1", goracle.Enumerated[int]{Cases: []int{0, 5}})
		p.Label = func(n int) string { return map[int]string{0: "a/b", 5: "aX2Fb"}[n] }
		goracle.Run(t, p)
	})
}

func TestSeeds(t *testing.T) {
	t.Run("user suite", func(t *testing.T) {
		zero := func(int) int { return 0 }
		goracle.Run(t, admits("seeds", goracle.Generated[int]{
			Arbitrary: amounts, Runs: 1, FixedSeeds: []uint64{1, 11},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "tea", Build: zero}, {Name: "tea for 10", Build: zero}},
		}))
	})
}

func TestWait(t *testing.T) {
	if os.Getenv("SPEND_WAIT") == "" {
		t.Skip()
	}
	time.Sleep(time.Hour)
}

func refuse(context.Context, *goracle.Campaign) error {
	if Allowed(0) {
		return fmt.Errorf("admitted 0")
	}
	return nil
}

func TestRefuse(t *testing.T) { refusing(t) }
`
	spendRuns = `
func cases(t *testing.T) {
	goracle.Config{EnvPrefix: "SHOP"}.Run(t, admits("zero", goracle.Enumerated[int]{Cases: []int{0, 1}}))
}

func spending(t *testing.T) {
	goracle.Run(t, admits("team/spending", goracle.Generated[int]{Arbitrary: amounts, Runs: 50}))
}

func refusing(t *testing.T) {
	goracle.Run(t, goracle.Custom{ID: "refuse", Owns: []string{"spend.go#Allowed"}, Units: []goracle.CustomUnit{{Name: "zero", Run: refuse}}})
}
`
	spendB = "package spend\n\nimport (\n\t\"testing\"\n\n\t\"github.com/chrisprijic/goracle\"\n)\n" + spendRuns
	// customTests declares main units m1 and m2 and the fault unit f. Each
	// judges the selected path once and records the replay. The main unit
	// that SPEND_FAIL names fails.
	customTests = `package spend

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func judged(name, fault string) goracle.CustomUnit {
	return goracle.CustomUnit{Name: name, Fault: fault, Run: func(_ context.Context, c *goracle.Campaign) error {
		p, err := c.Parameters(1)
		if err != nil {
			return err
		}
		failed := c.Run(p.Path, nil, func() error {
			return goracle.AtCheckpoint("admits", "allowed", func() error {
				if os.Getenv("SPEND_FAIL") == name {
					return errors.New("refused")
				}
				return nil
			})
		})
		c.RecordReplay(p, 1, failed)
		return nil
	}}
}

func TestCustom(t *testing.T) {
	goracle.Run(t, goracle.Custom{
		ID:    "custom",
		Law:   goracle.Law{Statement: "Only a positive request is admitted.", Authority: "Allowed documentation", Limits: "One request."},
		Owns:  []string{"spend.go#Allowed"},
		Units: []goracle.CustomUnit{judged("m1", ""), judged("m2", ""), judged("f", "f")},
	})
}
`
)

// TestReplayGuard runs the lines a real failure prints, in a shell, with
// the built goracle first on PATH, and judges the guard by its last line
// and exit status, as upstream's oracle-replay is judged
// (oracle-replay/index.mjs lines 318 to 422).
func TestReplayGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the printed commands need a POSIX shell")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Parallel()
	bin, dir := filepath.Dir(command(t)), t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".git/HEAD", "")
	write("go.mod", "module example.org/shop\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\n\nreplace github.com/chrisprijic/goracle => "+strconv.Quote(root)+"\n")
	write("spend/spend.go", spendGo)
	write("spend/a_test.go", spendTests+spendRuns)
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GORACLE_") || strings.HasPrefix(kv, "SHOP_")
	})
	env = append(env, "GOWORK=off", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir, tidy.Env = dir, env
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}

	lines := printed(t, dir, env)
	rerun, saved, replay, nested, seeded := lines["TestCases"]["Rerun"], lines["TestCases"]["Saved"], lines["TestSpending"]["Replay"], lines["TestSuite"]["Rerun"], lines["TestSeeds"]["Rerun"]
	if !strings.Contains(saved, " --env-prefix SHOP ") || !strings.Contains(replay, "GORACLE_PROPERTY='team/spending'") || !strings.Contains(replay, `\x252Fspending$`) {
		t.Fatalf("printed lines %q", lines)
	}
	cwd := dir
	guard := func(line, want string, code int) {
		t.Helper()
		sh := exec.Command("sh", "-c", line)
		sh.Dir, sh.Env = cwd, env
		var stdout bytes.Buffer
		sh.Stdout = &stdout
		err := sh.Run()
		got := 0
		if exit, ok := err.(*exec.ExitError); ok {
			got = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		all := strings.TrimRight(stdout.String(), "\n")
		last := all[strings.LastIndexByte(all, '\n')+1:]
		if !strings.HasPrefix(last, "goracle replay: "+want) || got != code {
			t.Errorf("%s\nexit %d, last line %q, want %q and exit %d\n%s", line, got, last, want, code, all)
		}
	}
	absent := "goracle replay -run '^TestSuite$/^user_suite$/^prop%2F1$/^absent$' spend/a_test.go"

	guard(saved, "property failed: zero in spend/a_test.go, unit 0", 1)
	guard(replay, "property failed: team/spending in spend/a_test.go, seed ", 1)
	guard(rerun, "failed: 1 of 1 test in spend/a_test.go: TestCases/zero/0", 1)
	guard(nested, "failed: 1 of 1 test in spend/a_test.go: TestSuite/user_suite/prop%2F1/a%2Fb", 1)
	guard(seeded, "failed: 1 of 1 test in spend/a_test.go: TestSeeds/user_suite/seeds/fixed_seed_1:_tea", 1)
	guard(absent, "never ran: no test in spend/a_test.go matched the pattern", 1)
	guard("goracle replay -run '^TestWait$' spend/a_test.go", "never ran: no test in spend/a_test.go matched the pattern", 1)
	guard("SPEND_WAIT=1 goracle replay -run '^TestWait$' spend/a_test.go -timeout 2s", "failed: 1 of 1 test in spend/a_test.go: TestWait (did not finish)", 1)

	write("spend/spend.go", strings.Replace(spendGo, "n >= 0", "n > 0", 1))
	guard(saved, "passed: zero in spend/a_test.go, unit 0", 0)
	guard(replay, "passed: team/spending in spend/a_test.go, seed ", 0)
	guard(rerun, "passed: 1 test in spend/a_test.go", 0)
	guard(nested, "passed: 1 test in spend/a_test.go", 0)
	guard(seeded, "passed: 1 test in spend/a_test.go", 0)

	// A user subtest that takes the property's name first runs alone under
	// the Replay line, and passes. Go names the property's subtest
	// team%2Fspending#01, which the pattern does not select.
	write("spend/spend.go", spendGo)
	write("spend/a_test.go", strings.Replace(spendTests, "func TestSpending(t *testing.T) { spending(t) }", `func TestSpending(t *testing.T) {
	t.Run("team%2Fspending", func(t *testing.T) { t.Run("random seed: generated", func(*testing.T) {}) })
	spending(t)
}`, 1)+spendRuns)
	guard(replay, "never ran: team/spending in spend/a_test.go, seed ", 1)

	// The Run calls move to b_test.go, so the lines that name a_test.go
	// run nothing, though a_test.go still declares the tests.
	write("spend/a_test.go", spendTests)
	write("spend/b_test.go", spendB)
	guard(replay, "never ran: team/spending in spend/a_test.go, seed ", 1)
	guard(rerun, "never ran: no test in spend/a_test.go matched the pattern", 1)

	// Without .git the lines name files from go.mod, so they work from the
	// module root and from the package, beside a b_test.go of another
	// package. TestCases and TestRefuse are declared in a_test.go, but their
	// units ran from b_test.go, the file the lines name. TestRefuse's line
	// selects the declaration, and each line counts one test.
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	write("b_test.go", "package shop\n")
	lines = printed(t, dir, env)
	for _, cwd = range []string{dir, filepath.Join(dir, "spend")} {
		guard(lines["TestCases"]["Saved"], "property failed: zero in spend/b_test.go, unit 0", 1)
		guard(lines["TestSpending"]["Replay"], "property failed: team/spending in spend/b_test.go, seed ", 1)
		guard(lines["TestCases"]["Rerun"], "failed: 1 of 1 test in spend/b_test.go: TestCases/zero/0", 1)
		guard(lines["TestRefuse"]["Rerun"], "failed: 1 of 1 test in spend/b_test.go: TestRefuse/refuse", 1)
	}
	abs := filepath.Join(dir, "spend", "b_test.go")
	guard("goracle replay -run '^TestCases$/^zero$/^0$' '"+abs+"'", "failed: 1 of 1 test in "+abs+": TestCases/zero/0", 1)

	// An ordinary subtest counts for the file that declares its test, and
	// for no other file, where the Run call it holds registers nothing.
	suite := "goracle replay -run '^TestSuite$/^user_suite$' "
	guard(suite+"spend/a_test.go", "failed: 1 of 1 test in spend/a_test.go: TestSuite/user_suite", 1)
	guard(suite+"spend/b_test.go", "never ran: no test in spend/b_test.go matched the pattern", 1)

	// A path replay of a custom declaration runs its main units and the
	// fault unit that GORACLE_CALIBRATION names. Each main unit witnesses
	// its run, so the guard fails when either fails. The fault unit runs
	// and witnesses nothing.
	write("spend/c_test.go", customTests)
	custom := "GORACLE_SEED=7 GORACLE_PATH=0 GORACLE_PROPERTY=custom GORACLE_CALIBRATION=f goracle replay -run '^TestCustom$' spend/c_test.go"
	guard(custom, "passed: custom in spend/c_test.go, seed 7, path 0", 0)
	guard("SPEND_FAIL=m2 "+custom, "property failed: custom in spend/c_test.go, seed 7, path 0", 1)
	guard("SPEND_FAIL=f "+custom, "ran custom in spend/c_test.go, seed 7, path 0, but go test exited 1", 1)

	// A line that names the package through a symbolic link runs it under
	// that name, so its Run calls are in the file the line names.
	if err := os.Symlink("spend", filepath.Join(dir, "alias")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	guard("goracle replay -run '^TestCases$/^zero$/^0$' alias/b_test.go", "failed: 1 of 1 test in alias/b_test.go: TestCases/zero/0", 1)
}

// printed runs the package's tests and returns each test's printed
// command lines by label.
func printed(t *testing.T, dir string, env []string) map[string]map[string]string {
	t.Helper()
	cmd := exec.Command("go", "test", "-count=1", "-json", "./spend")
	cmd.Dir, cmd.Env = dir, env
	out, _ := cmd.Output()
	command := regexp.MustCompile(`^\s*(Rerun|Replay|Saved): (.*)$`)
	lines := map[string]map[string]string{}
	scan := bufio.NewScanner(bytes.NewReader(out))
	scan.Buffer(nil, 1<<20)
	for scan.Scan() {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal(scan.Bytes(), &e) != nil || e.Action != "output" {
			continue
		}
		if m := command.FindStringSubmatch(strings.TrimSuffix(e.Output, "\n")); m != nil {
			root, _, _ := strings.Cut(e.Test, "/")
			if lines[root] == nil {
				lines[root] = map[string]string{}
			}
			if _, ok := lines[root][m[1]]; !ok {
				lines[root][m[1]] = m[2]
			}
		}
	}
	return lines
}

// A witness counts only for the selected property, seed and path in the
// target file, after at least one run, and under a token only for the
// unit of the token's test. The runner skips Run calls of other files, so
// the module above never writes the witnesses this test forges.
func TestWitnessMatch(t *testing.T) {
	seed := uint64(1)
	channel := filepath.Join(t.TempDir(), "witness.jsonl")
	match := `{"property":"p","seed":1,"path":"0","numRuns":1,"failed":true,"file":"a_test.go","test":"TestA/p/u","unit":"u"}`
	for _, c := range []struct {
		line           string
		token, reached bool
	}{
		{match, false, true},
		{strings.Replace(match, "a_test.go", "b_test.go", 1), false, false},
		{strings.Replace(match, `"numRuns":1`, `"numRuns":0`, 1), false, false},
		{strings.Replace(match, `"seed":1`, `"seed":null`, 1), false, false},
		{strings.Replace(match, `"seed":1`, `"seed":2`, 1), false, false},
		{match, true, true},
		{strings.Replace(match, "TestA/", "TestB/", 1), true, false},
	} {
		if err := os.WriteFile(channel, []byte(c.line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		q := replay{target: "a_test.go", want: &witness{Property: "p", Seed: &seed, Path: "0"}}
		if c.token {
			q.token, q.want.Test, q.want.Unit = "token", "TestA", "u"
		}
		if reached, failed, err := q.witnessed(channel); err != nil || reached != c.reached || failed != c.reached {
			t.Errorf("token %t, %s: reached %t, failed %t, %v", c.token, c.line, reached, failed, err)
		}
	}
}
