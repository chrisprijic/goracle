// A file replay needs one completed witness in the selected file, even
// when a second file registers the same property ID.
//
//	goracle replay --env-prefix SHOP ./-cases/case_test.go // → one selected case
package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type fileReplay struct {
	Second, Ambiguous, Select, WrongTest bool
}

func TestFileReplay(t *testing.T) {
	p := g.Property[fileReplay, bool]{
		ID:   "file-replay",
		Owns: []string{"replay.go#runReplay"},
		Law: g.Law{
			Name:      "file selection",
			Statement: "An explicit prefix resolves ambiguity. Only a completed case in the requested file and test qualifies.",
			Authority: "docs/reference.md Replay and fuzzing and goracle replay --help",
			Limits:    "Two files in one package, one path, one shared property ID, two environment prefixes.",
		},
		Cases: []g.Case[fileReplay]{
			{Name: "leading dash"},
			{Name: "second file", History: fileReplay{Second: true}},
			{Name: "wrong test", History: fileReplay{WrongTest: true}},
			{Name: "conflict", History: fileReplay{Ambiguous: true}},
			{Name: "explicit prefix", History: fileReplay{Ambiguous: true, Select: true}},
		},
		Model: func(h fileReplay) g.Trace[bool] {
			return g.Trace[bool]{{Checkpoint: "matched", Value: (!h.Ambiguous || h.Select) && !h.WrongTest}}
		},
		Driver: fileReplayDriver(t),
		Calibrations: []g.Calibration[fileReplay, bool]{
			{Name: "foreign witness", Case: "wrong test", Law: "file selection", Corrupt: func(t g.Trace[bool]) g.Trace[bool] { t[0].Value = true; return t }},
			{Name: "accepted ambiguity", Case: "conflict", Law: "file selection", Corrupt: func(t g.Trace[bool]) g.Trace[bool] { t[0].Value = true; return t }},
		},
	}
	p.Run(t)
}

func fileReplayDriver(t *testing.T) func(fileReplay, *g.Recorder[bool]) error {
	t.Helper()
	dir := t.TempDir()
	pkg := filepath.Join(dir, "-cases")
	if err := os.Mkdir(pkg, 0700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(pkg, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pkg, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/replay\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => \""+root+"\"\n")
	write("value.go", "package replay\nfunc Value() int { return 7 }\n")
	fixture := `package replay
import ("testing"; g "github.com/chrisprijic/goracle")
func TestFirst(t *testing.T) {
 p:=g.Property[int,int]{
  ID:"value", Owns:[]string{"value.go"}, Law:g.Law{Name:"same"},
  Cases:[]g.Case[int]{{Name:"input", History:7}},
  Driver:func(_ int,r *g.Recorder[int])error{r.Observe("result",Value());return nil},
  Model:func(n int)g.Trace[int]{return g.Trace[int]{{Checkpoint:"result",Value:n}}},
 }
 p.Run(t)
}`
	write("case_test.go", fixture)
	write("other_test.go", strings.Replace(fixture, "TestFirst", "TestSecond", 1))
	return func(h fileReplay, r *g.Recorder[bool]) error {
		file := "./-cases/case_test.go"
		if h.Second {
			file = "./-cases/other_test.go"
		}
		args := []string{"replay", file}
		if h.Select {
			args = append(args, "--env-prefix", "SHOP")
		}
		if h.WrongTest {
			args = append(args, "-t", "^TestSecond$")
		}
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "SHOP_SEED=42", "SHOP_PATH=0", "SHOP_PROPERTY=value")
		if h.Ambiguous {
			cmd.Env = append(cmd.Env, "ALT_SEED=1", "ALT_PATH=0", "ALT_PROPERTY=unknown")
		}
		b, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return err
		}
		matched := err == nil
		if !matched && !strings.Contains(string(b), "never ran") && !strings.Contains(string(b), "multiple replay prefixes") {
			return errors.New(string(b))
		}
		r.Observe("matched", matched)
		return nil
	}
}
