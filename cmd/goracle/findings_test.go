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

func TestUnchangedCodeFindings(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the printed replay line needs a POSIX shell")
	}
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
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	src := read("queryids.go")
	for _, tc := range []struct{ scenario, source, comparison string }{
		{"clean", src, ""},
		{"null", strings.Replace(src, "[]string{}", "[]string(nil)", 1), "contract"},
		{"unsorted", strings.Replace(src, "slices.Sort", "slices.Reverse", 1), "history-relation"},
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
			line := regexp.MustCompile(`(?m)^  replay: (.*)$`).FindStringSubmatch(string(log))
			if line == nil {
				t.Fatalf("no replay line\n%s", log)
			}
			replay := func() ([]byte, error) {
				cmd := exec.Command("sh", "-c", line[1])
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
