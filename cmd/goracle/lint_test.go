package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/oraclelint"
)

var src = filepath.Join("..", "..", "internal", "oraclelint", "testdata", "src")

func invoke(args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	code = runLint(args, &out, &errs)
	return code, out.String(), errs.String()
}

func TestLintExitCodes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"clean", []string{filepath.Join(src, "clean")}, 0},
		{"diagnostics", []string{filepath.Join(src, "owns")}, 1},
		{"unknown config", []string{"-config", "all", filepath.Join(src, "clean")}, 2},
		{"help", []string{"-h"}, 0},
		{"unknown flag", []string{"-fix"}, 2},
		{"missing path", []string{filepath.Join(src, "absent")}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := invoke(tt.args...)
			if code != tt.code {
				t.Errorf("exit %d, want %d\nstdout: %s\nstderr: %s", code, tt.code, stdout, stderr)
			}
			if tt.code == 2 && stderr == "" {
				t.Error("no error on stderr")
			}
		})
	}
}

func TestText(t *testing.T) {
	code, stdout, _ := invoke("-config", "recommended", filepath.Join(src, "no-oracle-disable"))
	// Paths outside the working directory print in full.
	abs, err := filepath.Abs(filepath.Join(src, "no-oracle-disable", "quota_oracle_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	want := abs + ":6:1: oracle/no-oracle-disable (oracleDisable): "
	if code != 1 || !strings.HasPrefix(stdout, want) || strings.Count(stdout, "\n") != 1 {
		t.Errorf("exit %d, stdout:\n%s\nwant one line starting %q", code, stdout, want)
	}
}

func TestJSON(t *testing.T) {
	_, stdout, _ := invoke("-json", "-config", "production", filepath.Join(src, "no-oracle-disable"))
	var got []oraclelint.Diagnostic
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("%v\n%s", err, stdout)
	}
	if len(got) != 7 {
		t.Errorf("got %d diagnostics, want 7", len(got))
	}
	for _, d := range got {
		if d.Rule != "oracle/no-oracle-disable" || d.ID != "oracleDisable" || d.Line == 0 || d.Column == 0 || d.Message == "" {
			t.Errorf("incomplete diagnostic %+v", d)
		}
	}
	code, stdout, _ := invoke("-json", filepath.Join(src, "clean"))
	if code != 0 || strings.TrimSpace(stdout) != "[]" {
		t.Errorf("clean: exit %d, stdout %q, want []", code, stdout)
	}
}

func TestRules(t *testing.T) {
	code, stdout, _ := invoke("-rules", "-config", "production")
	if code != 0 || stdout != "oracle/no-oracle-disable\noracle/probe-form\n" {
		t.Errorf("exit %d, stdout %q", code, stdout)
	}
}

func TestEnvPrefix(t *testing.T) {
	dir := filepath.Join(src, "replayable-seed")
	_, base, _ := invoke(dir)
	_, renamed, _ := invoke("-env-prefix", "QUOTA", dir)
	if !strings.Contains(base, "sets GORACLE_SEED") || strings.Contains(renamed, "sets GORACLE_SEED") {
		t.Errorf("-env-prefix QUOTA should stop the GORACLE_SEED report\nbase:\n%s\nrenamed:\n%s", base, renamed)
	}
}
