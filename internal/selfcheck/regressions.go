package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type regression struct{ file, find, replace, test, reason string }

var regressions = []regression{
	{"cmd/goracle/replay.go", "os.Interrupt, syscall.SIGTERM", "os.Interrupt, syscall.SIGINT", "TestReplayCleanup", `violation law "cleanup"`},
	{"internal/oraclelint/rule_disabled.go", "ok && n <= 1", "ok && n < 1", "TestReplayObservation", `violation law "replay observation reports"`},
	{"internal/reuse/store.go", "return writeAtomic(name, encodeEntry(sum, data))", "return os.WriteFile(name, encodeEntry(sum, data), 0600)", "TestStorePublication", `violation law "whole entry"`},
	{"internal/reuse/client.go", "startup != nil && !st.lockHeld()", "!st.lockHeld()", "TestManyClientsStartOneDaemon", "six clients launched"},
	{"route.go", "p.fixed != nil && p.Seed == *p.fixed", "p.fixed != nil", "TestRouteHistory", `violation law "provenance"`},
	{"config.go", "r.Seed = &seed", "_ = seed", "TestProcessConfig", `violation law "snapshot"`},
	{"clock.go", "if turns < 0 {", "if turns < 0 { return false;", "TestTurnDeadline", `violation law "completion"`},
}

func (f regression) check(out string) error {
	src, err := os.ReadFile(f.file)
	if err != nil {
		return err
	}
	if bytes.Count(src, []byte(f.find)) != 1 {
		return fmt.Errorf("%s no longer matches exactly once", f.file)
	}
	path := filepath.Join(out, f.test+".go")
	if err = os.WriteFile(path, bytes.Replace(src, []byte(f.find), []byte(f.replace), 1), 0600); err != nil {
		return err
	}
	original, err := filepath.Abs(f.file)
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
		args := []string{"test", "-count=1", "-v", "-run", "^" + f.test + "$"}
		cmd := exec.Command("go", append(args, "./"+filepath.Dir(f.file))...)
		cmd.Env = append(os.Environ(), "ORACLE_SEED=42")
		if broken {
			// The CLI tests also build the command in a child process.
			cmd.Env = append(cmd.Env, "GOFLAGS="+os.Getenv("GOFLAGS")+" "+strconv.Quote("-overlay="+overlay))
		}
		b, err := cmd.CombinedOutput()
		log := string(b)
		if !broken && err == nil && strings.Contains(log, "--- PASS: "+f.test+" (") {
			continue
		}
		if broken && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 && strings.Contains(log, "--- FAIL: "+f.test+" (") && strings.Contains(log, f.reason) {
			continue
		}
		return fmt.Errorf("%s injected=%t unexpected result %v\n%s", f.test, broken, err, b)
	}
	fmt.Printf("- %s passed clean and rejected the edit in %s.\n", f.test, f.file)
	return nil
}
