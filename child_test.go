package goracle

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// childRun is one go test run of a fixture package under testdata and what
// it must show. A fixture's want.json lists its runs, so the expectation is
// written beside the fixture and never derived from the runner's output.
// Every "testdata/<fixture>/" in want.json stands for the fixture's
// directory as the runner prints it.
type childRun struct {
	// Args are go test flags, after -count=1 and before the package.
	Args []string
	// Env is added to an environment that holds no GORACLE_ variable.
	Env []string
	// Token, when set, is a GORACLE_REPLAY token's JSON, which the run sets
	// in base64.
	Token json.RawMessage
	// Tests are the tests that started, in order, with how each ended:
	// pass, fail, skip, or unfinished when the process ended first. They
	// are read from -json events, so a run without -json lists none.
	Tests []childTest
	// Output must appear in this order in the whole output, standard
	// output and standard error together.
	Output []string
	// Absent must not appear anywhere in the output.
	Absent []string
	// Once must appear exactly once in the output.
	Once []string
	// Manifest, when set, are the lines the run must append to the
	// GORACLE_MANIFEST file it gets, in order, each compared as JSON.
	Manifest []json.RawMessage
	// Records, when set, are the final evidence records the run must write
	// to the GORACLE_EVIDENCE_DIR it gets, by test name. Each record must
	// hold the fields given, and no other test may have one. Selected,
	// when set, is the list of tests the run finds there, Active the
	// record the run leaves there when its process dies inside a unit, and
	// Startup the fields its startup record must hold.
	Records  map[string]json.RawMessage
	Selected []string
	Active   json.RawMessage
	Startup  json.RawMessage
	// Witnesses, when set, are the lines the run must append to the
	// GORACLE_REPLAY_WITNESS file it gets, in order, each compared as JSON.
	Witnesses []json.RawMessage
	// Replays runs each Replay and Saved line of the output in a POSIX
	// shell, from the directory its file is relative to. Each must fail one
	// unit after one driver call, which the fixture's drivers count by
	// printing driverCalled, and print the first Counterexample or History
	// line of the test that printed the command.
	Replays bool
}

// posix reports whether run expects a command as a POSIX shell reads it,
// which Windows prints as a PowerShell line and a cmd line instead.
func (run childRun) posix() bool {
	return run.Replays || slices.ContainsFunc(slices.Concat(run.Output, run.Once), posixLabel.MatchString)
}

type childTest struct{ Test, Result string }

// driverCalled is the line a fixture's driver prints on each call.
const driverCalled = "driver called"

func TestChildFixtures(t *testing.T) {
	wants, err := filepath.Glob("testdata/*/want.json")
	if err != nil || len(wants) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GORACLE_") })
	for _, want := range wants {
		dir := filepath.Dir(want)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(want)
			if err != nil {
				t.Fatal(err)
			}
			root, printed := printedDir(t, dir)
			b = bytes.ReplaceAll(b, []byte("testdata/"+filepath.Base(dir)+"/"), []byte(printed))
			var runs []childRun
			if err := json.Unmarshal(b, &runs); err != nil {
				t.Fatalf("%s: %v", want, err)
			}
			for _, run := range runs {
				where := strings.Join(run.Args, " ")
				if runtime.GOOS == "windows" && run.posix() {
					t.Logf("go test %s: skipped, as it expects POSIX command text", where)
					continue
				}
				cmd := exec.Command("go", append(append([]string{"test", "-count=1"}, run.Args...), "./"+dir)...)
				cmd.Env = append(slices.Clip(env), run.Env...)
				if run.Token != nil {
					cmd.Env = append(cmd.Env, "GORACLE_REPLAY="+base64.RawURLEncoding.EncodeToString(run.Token))
				}
				manifest, dir := filepath.Join(t.TempDir(), "manifest"), t.TempDir()
				if run.Manifest != nil {
					cmd.Env = append(cmd.Env, "GORACLE_MANIFEST="+manifest)
				}
				if run.Records != nil {
					cmd.Env = append(cmd.Env, "GORACLE_EVIDENCE_DIR="+dir)
				}
				witness := filepath.Join(dir, "witness")
				if run.Witnesses != nil {
					cmd.Env = append(cmd.Env, "GORACLE_REPLAY_WITNESS="+witness)
				}
				if run.Selected != nil {
					b, _ := json.Marshal(run.Selected)
					if err := os.WriteFile(filepath.Join(dir, "selected"), b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				out, _ := cmd.CombinedOutput()
				tests, outputs := readChild(out)
				text := string(out)
				if slices.Contains(run.Args, "-json") {
					text = strings.Join(outputs[""], "")
				}
				if !slices.Equal(tests, run.Tests) {
					t.Errorf("go test %s: tests %v, want %v\n%s", where, tests, run.Tests, text)
				}
				rest := text
				for _, s := range run.Output {
					i := strings.Index(rest, s)
					if i < 0 {
						t.Errorf("go test %s: the output lacks %q after what came before it\n%s", where, s, text)
						break
					}
					rest = rest[i+len(s):]
				}
				for _, s := range run.Absent {
					if strings.Contains(text, s) {
						t.Errorf("go test %s: the output holds %q\n%s", where, s, text)
					}
				}
				for _, s := range run.Once {
					if n := strings.Count(text, s); n != 1 {
						t.Errorf("go test %s: the output holds %q %d times, not once\n%s", where, s, n, text)
					}
				}
				if run.Manifest != nil {
					sameLines(t, "go test "+where+": the manifest", manifest, run.Manifest)
				}
				if run.Records != nil {
					sameRecords(t, where, dir, run)
				}
				if run.Witnesses != nil {
					sameLines(t, "go test "+where+": the witness file", witness, run.Witnesses)
				}
				if run.Replays {
					replayAll(t, env, root, where, text, outputs)
				}
			}
		})
	}
}

// A passing campaign logs its seed and reach lines to its test, so go test
// prints neither, even in the package's own directory, where it streams
// the test binary's output as it runs.
func TestAPassPrintsNoSeedOrReach(t *testing.T) {
	cmd := exec.Command("go", "test", "-count=1", "-run", "^TestDefault$")
	cmd.Dir, cmd.Env = filepath.Join("testdata", "campaigns"), cleanEnv()
	out, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("GORACLE_SEED {")) || bytes.Contains(out, []byte(" reach {")) {
		t.Errorf("go test in testdata/campaigns: %v\n%s", err, out)
	}
}

// sameLines fails t unless the file at path holds want's lines, in order,
// each equal to its line as JSON. A missing file holds none.
func sameLines(t *testing.T, what, path string, want []json.RawMessage) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	got := slices.Collect(strings.Lines(string(b)))
	same := len(got) == len(want)
	for i := 0; same && i < len(got); i++ {
		var g, w any
		same = json.Unmarshal([]byte(got[i]), &g) == nil && json.Unmarshal(want[i], &w) == nil && reflect.DeepEqual(g, w)
	}
	if !same {
		t.Errorf("%s holds\n%s\nwant\n%s", what, b, want)
	}
}

// sameRecords fails t unless dir holds a final record for each test of
// run.Records with the fields it gives, and none for any other test, an
// active record with the fields of run.Active, or none when it is nil, and
// a startup record with the fields of run.Startup, when it is set.
func sameRecords(t *testing.T, where, dir string, run childRun) {
	units, startup, err := evidence.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]evidence.Record)
	var active *evidence.Record
	for _, u := range units {
		if u.Phase == evidence.Active {
			active = &u.Record
		} else {
			got[u.Test] = u.Record
		}
	}
	for test, fields := range run.Records {
		if r, ok := got[test]; !ok || !holds(r, fields) {
			t.Errorf("go test %s: the record of %s is %+v, want %s", where, test, r, fields)
		}
	}
	for test := range got {
		if _, ok := run.Records[test]; !ok {
			t.Errorf("go test %s: %s wrote a record", where, test)
		}
	}
	if (active != nil) != (run.Active != nil) || active != nil && !holds(*active, run.Active) {
		t.Errorf("go test %s: the active record is %+v, want %s", where, active, run.Active)
	}
	if run.Startup != nil && !holds(startup, run.Startup) {
		t.Errorf("go test %s: the startup record is %+v, want %s", where, startup, run.Startup)
	}
}

// holds reports whether v, as JSON, has each field of want with its value.
func holds(v any, want json.RawMessage) bool {
	b, err := json.Marshal(v)
	var got, fields map[string]any
	if err != nil || json.Unmarshal(b, &got) != nil || json.Unmarshal(want, &fields) != nil {
		return false
	}
	for k, w := range fields {
		if !reflect.DeepEqual(got[k], w) {
			return false
		}
	}
	return true
}

// printedDir is the directory the runner names test files from, for the
// fixture package dir, and how it prints dir.
func printedDir(t *testing.T, dir string) (root, printed string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	root = evidence.Root(abs)
	rel, err := filepath.Rel(root, abs)
	if err != nil {
		t.Fatal(err)
	}
	return root, filepath.ToSlash(rel) + "/"
}

var (
	posixLabel  = regexp.MustCompile(`(?:Rerun|Replay|Saved): `)
	commandLine = regexp.MustCompile(`(?m)^[ \t]*(?:Replay|Saved): (.*)$`)
	shown       = regexp.MustCompile(`(?m)^[ \t]*((?:Counterexample|History): .*)$`)
	// rerunLine is a Rerun line in the form replay runs on this system.
	rerunLine = regexp.MustCompile(`(?m)^[ \t]*Rerun(?: \(PowerShell\))?: (.*)$`)
)

// A custom runner that fails on few seeds fails at the seed the goracle
// command drew under its own prefix, in a history that only the runs
// multiplier adds and after the runner also built a pinned plan. The Rerun
// line it prints fails the same unit again.
func TestCustomRerunFailsAgain(t *testing.T) {
	t.Parallel()
	env := cleanEnv()
	cmd := exec.Command("go", "test", "-count=1", "-run", "^TestSeeds$", "./testdata/custom")
	cmd.Env = append(slices.Clip(env), "GORACLE_RUNNING_PREFIX=SHOP", "SHOP_SEED=20261316", "SHOP_RUNS_MULTIPLIER=2", "GORACLE_DRAWN_SEED=true")
	out, _ := cmd.CombinedOutput()
	m := rerunLine.FindSubmatch(out)
	if m == nil {
		t.Fatalf("the failure printed no Rerun line\n%s", out)
	}
	root, _ := printedDir(t, "testdata/custom")
	ran, _ := readChild(replay(t, env, root, string(m[1])))
	if !slices.Contains(ran, childTest{"TestSeeds/seeds/draws", "fail"}) {
		t.Errorf("%s ran %v, want TestSeeds/seeds/draws to fail again", m[1], ran)
	}
}

// replayAll runs each Replay and Saved line that a test printed. A run
// without -json is one test.
func replayAll(t *testing.T, env []string, root, where, text string, outputs map[string][]string) {
	tests := map[string]string{"": text}
	if len(outputs) > 1 {
		delete(tests, "")
		for test, lines := range outputs {
			if test != "" {
				tests[test] = strings.Join(lines, "")
			}
		}
	}
	n := 0
	for _, text := range tests {
		want := shown.FindStringSubmatch(text)
		for _, m := range commandLine.FindAllStringSubmatch(text, -1) {
			n++
			if want == nil {
				t.Errorf("go test %s: %q follows no Counterexample or History line", where, m[1])
				continue
			}
			ran, outputs := readChild(replay(t, env, root, m[1]))
			var failed []string
			for _, r := range ran {
				if r.Result == "fail" && !slices.ContainsFunc(ran, func(c childTest) bool { return strings.HasPrefix(c.Test, r.Test+"/") }) {
					failed = append(failed, r.Test)
				}
			}
			out := strings.Join(outputs[""], "")
			if len(failed) != 1 || strings.Count(out, driverCalled) != 1 || !strings.Contains(out, want[1]+"\n") {
				t.Errorf("go test %s: %q failed %v, called the driver %d times, and printed %q: %v\n%s",
					where, m[1], failed, strings.Count(out, driverCalled), want[1], strings.Contains(out, want[1]+"\n"), out)
			}
		}
	}
	if n == 0 {
		t.Errorf("go test %s printed no Replay or Saved line\n%s", where, text)
	}
}

// replay runs line, a printed Replay or Saved command, from root, with env,
// and returns its output: in a POSIX shell, or on Windows in PowerShell,
// whose line Windows prints first. The goracle that the shell finds runs
// go test -json with the pattern on the package of the file.
func replay(t *testing.T, env []string, root, line string) []byte {
	sh := exec.Command("sh", "-c", line)
	if runtime.GOOS == "windows" {
		stub := "function goracle { if (($args[0] + ' ' + $args[1]) -ne 'replay -run') { exit 2 }; go test -count=1 -json -run $args[2] ('./' + (Split-Path $args[3])) }; "
		sh = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", stub+line)
	} else {
		bin := t.TempDir()
		stub := "#!/bin/sh\n[ \"$1 $2\" = 'replay -run' ] || exit 2\nexec go test -count=1 -json -run \"$3\" \"./$(dirname \"$4\")\"\n"
		if err := os.WriteFile(filepath.Join(bin, "goracle"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		env = append(slices.Clip(env), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	sh.Dir = root
	sh.Env = env
	out, _ := sh.CombinedOutput()
	return out
}

// readChild reads go test -json output: each test that started, in order,
// with its result, and the output of each test, the empty name holding
// all of it. A line that is no event counts as output of no test.
func readChild(out []byte) (tests []childTest, outputs map[string][]string) {
	outputs = make(map[string][]string)
	index := make(map[string]int)
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal(lines.Bytes(), &e) != nil {
			outputs[""] = append(outputs[""], lines.Text()+"\n")
			continue
		}
		if e.Action == "output" {
			outputs[""] = append(outputs[""], e.Output)
			if e.Test != "" {
				outputs[e.Test] = append(outputs[e.Test], e.Output)
			}
		}
		switch {
		case e.Test == "":
		case e.Action == "run":
			index[e.Test] = len(tests)
			tests = append(tests, childTest{e.Test, "unfinished"})
		case e.Action == "pass", e.Action == "fail", e.Action == "skip":
			tests[index[e.Test]].Result = e.Action
		}
	}
	return tests, outputs
}
