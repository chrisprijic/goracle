package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type regression struct{ File, Find, Replace, Test, Reason string }

const faultsFile = "internal/selfcheck/testdata/regressions.json"

func faults(name string) ([]regression, error) {
	raw, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	var edits []regression
	if err := json.Unmarshal(raw, &edits); err != nil {
		return nil, err
	}
	if len(edits) == 0 {
		return nil, fmt.Errorf("empty regressions in %s", name)
	}
	for i, f := range edits {
		if f.File == "" || f.Find == "" || f.Find == f.Replace || f.Test == "" || f.Reason == "" || slices.Contains(edits[:i], f) {
			return nil, fmt.Errorf("invalid regression %d in %s", i, name)
		}
	}
	return edits, nil
}

func checkRegressions(out string, bootstrap bool) error {
	edits, err := faults(faultsFile)
	if err != nil {
		return err
	}
	if !bootstrap {
		base, err := faults(filepath.Join(out, "previous", faultsFile))
		if err != nil {
			return err
		}
		for _, prior := range base {
			if !slices.Contains(edits, prior) {
				return fmt.Errorf("lost or changed regression %+v", prior)
			}
		}
	}
	passed := map[string]bool{}
	for _, f := range edits {
		if err := f.check(out, passed[f.Test]); err != nil {
			return err
		}
		passed[f.Test] = true
	}
	return nil
}

func (f regression) check(out string, cleanPassed bool) error {
	src, err := os.ReadFile(f.File)
	if err != nil {
		return err
	}
	if bytes.Count(src, []byte(f.Find)) != 1 {
		return fmt.Errorf("%s no longer matches exactly once", f.File)
	}
	path := filepath.Join(out, f.Test+".go")
	if err = os.WriteFile(path, bytes.Replace(src, []byte(f.Find), []byte(f.Replace), 1), 0600); err != nil {
		return err
	}
	original, err := filepath.Abs(f.File)
	if err != nil {
		return err
	}
	spec, err := json.Marshal(map[string]any{"Replace": map[string]string{original: path}})
	if err != nil {
		return err
	}
	overlay := path + ".json"
	if err = os.WriteFile(overlay, spec, 0600); err != nil {
		return err
	}
	for _, broken := range []bool{false, true} {
		if !broken && cleanPassed {
			continue
		}
		args := []string{"test", "-count=1", "-v", "-run", "^" + f.Test + "$"}
		cmd := exec.Command("go", append(args, "./"+filepath.Dir(f.File))...)
		cmd.Env = append(os.Environ(), "ORACLE_SEED=42")
		if broken {
			// The CLI tests also build the command in a child process.
			cmd.Env = append(cmd.Env, "GOFLAGS="+os.Getenv("GOFLAGS")+" "+strconv.Quote("-overlay="+overlay))
		}
		b, err := cmd.CombinedOutput()
		log := string(b)
		if !broken && err == nil && strings.Contains(log, "--- PASS: "+f.Test+" (") {
			continue
		}
		if broken && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 && strings.Contains(log, "--- FAIL: "+f.Test+" (") && strings.Contains(log, f.Reason) {
			continue
		}
		return fmt.Errorf("%s injected=%t unexpected result %v\n%s", f.Test, broken, err, b)
	}
	fmt.Printf("- %s passed clean and rejected the edit to `%s` in %s.\n", f.Test, f.Find, f.File)
	return nil
}
