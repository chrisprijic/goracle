package main

import (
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

// replayLine is a baseline replay line in the form that shell runs.
var replayLine = regexp.MustCompile(`(?m)^  replay(?: \(PowerShell\))?: (.*)$`)

// shell runs a printed line in a POSIX shell, or on Windows in PowerShell,
// whose line Windows prints first, and exits with the line's exit code.
func shell(line string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", line+"; exit $LASTEXITCODE")
	}
	return exec.Command("sh", "-c", line)
}

func TestUnchangedCodeFindings(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	mod := "module example.org/queries\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n"
	write("go.mod", mod)
	for _, file := range []string{"queryids.go", "queryids_oracle_test.go"} {
		b, err := os.ReadFile(filepath.Join(root, "examples", "queryids", file))
		if err != nil {
			t.Fatal(err)
		}
		write(file, strings.ReplaceAll(string(b), "github.com/chrisprijic/goracle/examples/queryids", "example.org/queries"))
	}
	if out, err := exec.Command("go", "-C", dir, "mod", "tidy").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	bin := filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", "build", "-o", dir, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	src := read("queryids.go")
	for _, tc := range []struct{ scenario, source, comparison string }{
		{"clean", src, ""},
		{"null", strings.Replace(src, "[]string{}", "[]string(nil)", 1), "contract"},
		{"unsorted", strings.Replace(src, "slices.Sort", "slices.Reverse", 1), "contract"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			write("queryids.go", tc.source)
			command := exec.Command(bin, "gaps", "--package", dir, "--source", "queryids.go", "--no-store", "--out", filepath.Join(dir, tc.scenario))
			command.Env = append(os.Environ(), "GOWORK=off")
			log, err := command.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, log)
			}
			var rep report
			if err := json.Unmarshal([]byte(read(tc.scenario+"/results.json")), &rep); err != nil {
				t.Fatal(err)
			}
			md := read(tc.scenario + "/summary.md")
			plain, mutants, ok := strings.Cut(md, "## Mutation testing")
			if !ok || !strings.Contains(plain, "## Unchanged code") || !strings.Contains(mutants, "injected changes") {
				t.Fatal(md)
			}
			if tc.comparison == "" {
				if rep.Provisional || len(rep.Findings) > 0 || !slices.ContainsFunc(rep.Results, func(m result) bool { return m.Outcome == "killed" }) || strings.Contains(string(log), "goracle gaps: baseline fail") {
					t.Fatal(string(log))
				}
				return
			}
			if !rep.Provisional || len(rep.Findings) == 0 || !strings.Contains(string(log), "goracle gaps: baseline fail") || !strings.Contains(plain, "queryids.Encode documentation") {
				t.Fatal(string(log))
			}
			for _, f := range rep.Findings {
				if f.Comparison != tc.comparison || f.Authority == "" || f.Kind != "violation" || strings.Contains(f.Test, "calibration") {
					t.Fatalf("%+v", f)
				}
			}
			line := replayLine.FindStringSubmatch(string(log))
			if line == nil {
				t.Fatalf("no replay line\n%s", log)
			}
			replay := func() ([]byte, error) {
				cmd := shell(line[1])
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
				return cmd.CombinedOutput()
			}
			if out, err := replay(); err == nil || !strings.Contains(string(out), "\ngoracle replay: failed: 1 of 1 test in ") {
				t.Fatalf("failed to reproduce %s: %v %s", line[1], err, out)
			}
			write("queryids.go", src)
			if out, err := replay(); err != nil || !strings.Contains(string(out), "\ngoracle replay: passed: 1 test in ") {
				t.Fatalf("replay after repair: %v %s", err, out)
			}
		})
	}
}

// Each failing oracle file's replay line reproduces its first failure, a
// case, a fixed seed unit or a random unit, under the default prefix and
// under another one. A rerun line sets the seed under the prefix its
// Config reads, GORACLE for a zero Config, and no other, which TestD's
// Config retires. Each law line holds the difference and both values.
// TestE's Config reads the other prefix, so it fails before its units, and
// its failing line holds the error it reported.
func TestBaselineReplayLines(t *testing.T) {
	seeded := "GORACLE_SEED=1 goracle replay "
	if runtime.GOOS == "windows" {
		seeded = "$env:GORACLE_SEED='1'; goracle replay "
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir, bin := t.TempDir(), t.TempDir()
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	oracle := func(test, run, histories string) string {
		return "package spend\n\nimport (\n\t\"testing\"\n\n\t\"github.com/chrisprijic/goracle\"\n)\n\nfunc " + test + "(t *testing.T) { " + run + "(t, admits(" + histories + ")) }\n"
	}
	files := map[string]string{
		"go.mod":   "module example.org/spend\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\n\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n",
		"spend.go": spendGo,
		"admits_test.go": `package spend

import (
	"context"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

var draws = gen.Integer(0, 1)

func admits(id string, histories goracle.Histories[int]) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID: id, Law: goracle.Law{Statement: "Only a positive request is admitted.", Authority: "Allowed documentation", Limits: "Requests 0 and 1."},
		Owns: []string{"spend.go#Allowed"}, Histories: histories,
		Model: func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	}
}
`,
		"a_test.go": oracle("TestA", "goracle.Run", `"a", goracle.Enumerated[int]{Cases: []int{1, 0}}`),
		"b_test.go": oracle("TestB", "goracle.Run", `"b", goracle.Generated[int]{Arbitrary: draws, Runs: 20, FixedSeeds: []uint64{1}}`),
		"c_test.go": oracle("TestC", "goracle.Run", `"c", goracle.Generated[int]{Arbitrary: draws, Runs: 20}`),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "GOWORK=off", "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir, tidy.Env = dir, env
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, prefix := range []string{"GORACLE", "SHOP"} {
		other := map[string]string{"GORACLE": "SHOP", "SHOP": "GORACLE"}[prefix]
		config := "goracle.Config{EnvPrefix: " + strconv.Quote(prefix) + ", RetiredVariables: []string{" + strconv.Quote(other+"_SEED") + "}}.Run"
		if err := os.WriteFile(filepath.Join(dir, "d_test.go"), []byte(oracle("TestD", config, `"d", goracle.Enumerated[int]{Cases: []int{1, 0}}`)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "e_test.go"), []byte(oracle("TestE", "goracle.Config{EnvPrefix: "+strconv.Quote(other)+"}.Run", `"e", goracle.Enumerated[int]{Cases: []int{1}}`)), 0o600); err != nil {
			t.Fatal(err)
		}
		gaps := exec.Command(filepath.Join(bin, "goracle"), "gaps", "--package", dir, "--source", "spend.go", "--no-store", "--env-prefix", prefix, "--out", filepath.Join(dir, prefix))
		gaps.Env = env
		log, _ := gaps.Output()
		lines := replayLine.FindAllSubmatch(log, -1)
		if len(lines) != 4 || !strings.Contains(string(lines[0][1]), seeded) || len(regexp.MustCompile(`(?m)^  law: .*: \x60 observation 0 differs from the owed observation\\nActual: `).FindAll(log, -1)) != 4 {
			t.Fatalf("%s: want four replay and law lines\n%s", prefix, log)
		}
		if !regexp.MustCompile(`\n  failing: \x60 TestE \x60: \x60 e_test.go:\d+: goracle: the configured prefix ` + other + ` differs`).Match(log) {
			t.Errorf("%s: TestE's failing line lacks its error\n%s", prefix, log)
		}
		for i, want := range []string{"failed: 1 of 1 test in a_test.go: TestA/a/0", "property failed: b in b_test.go, seed 1, path ", "property failed: c in c_test.go, seed ", "failed: 1 of 1 test in d_test.go: TestD/d/0"} {
			sh := shell(string(lines[i][1]))
			sh.Dir, sh.Env = dir, env
			out, _ := sh.CombinedOutput()
			if !strings.Contains(string(out), "\ngoracle replay: "+want) {
				t.Errorf("%s: %s did not reproduce its failure\n%s", prefix, lines[i][1], out)
			}
		}
	}
}
