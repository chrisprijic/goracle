package goracle_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// childRun is one go test run of a fixture package under testdata and what
// it must show. A fixture's want.json lists its runs, so the expectation is
// written beside the fixture and never derived from the runner's output.
type childRun struct {
	// Args are go test flags, after -count=1 and before the package.
	Args []string
	// Env is added to an environment that holds no GORACLE_ variable.
	Env []string
	// Tests are the tests that started, in order, with how each ended:
	// pass, fail, skip, or unfinished when the process ended first. They
	// are read from -json events, so a run without -json lists none.
	Tests []childTest
	// Output must appear in this order in the whole output, standard
	// output and standard error together.
	Output []string
	// Absent must not appear anywhere in the output.
	Absent []string
}

type childTest struct{ Test, Result string }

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
			var runs []childRun
			if err := json.Unmarshal(b, &runs); err != nil {
				t.Fatalf("%s: %v", want, err)
			}
			for _, run := range runs {
				cmd := exec.Command("go", append(append([]string{"test", "-count=1"}, run.Args...), "./"+dir)...)
				cmd.Env = append(slices.Clip(env), run.Env...)
				out, _ := cmd.CombinedOutput()
				tests, text := readChild(out, slices.Contains(run.Args, "-json"))
				where := strings.Join(run.Args, " ")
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
			}
		})
	}
}

// readChild reads go test's output. With events, it takes each -json
// event's test result and output, and any other line as it is.
func readChild(out []byte, events bool) (tests []childTest, text string) {
	var b strings.Builder
	index := make(map[string]int)
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e struct{ Action, Test, Output string }
		if !events || json.Unmarshal(lines.Bytes(), &e) != nil {
			b.Write(lines.Bytes())
			b.WriteByte('\n')
			continue
		}
		b.WriteString(e.Output)
		if e.Test == "" {
			continue
		}
		switch e.Action {
		case "run":
			index[e.Test] = len(tests)
			tests = append(tests, childTest{e.Test, "unfinished"})
		case "pass", "fail", "skip":
			tests[index[e.Test]].Result = e.Action
		}
	}
	return tests, b.String()
}
