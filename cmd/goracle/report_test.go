package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The report files use upstream's names, and results.jsonl holds each
// result as it finished (check.mjs lines 3295 to 3298, 3549 and 3756 to
// 3794). Two runs of the same inputs have the same run id.
func TestReportFiles(t *testing.T) {
	var ids []string
	for _, name := range []string{"a", "b"} {
		dir := filepath.Join(t.TempDir(), name)
		var output bytes.Buffer
		if code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--only", "meter.go:16:8", "--out", dir}, &output, &output); code != 0 {
			t.Fatalf("exit %d\n%s", code, output.String())
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rep struct {
			Run     struct{ ID, Inputs string }
			Options struct {
				Pkg  string
				Seed uint64
				Only []string
			}
			Results []map[string]any
		}
		if err := json.Unmarshal(b, &rep); err != nil {
			t.Fatal(err)
		}
		var top map[string]any
		if err := json.Unmarshal(b, &top); err != nil {
			t.Fatal(err)
		}
		if len(rep.Results) != 1 || rep.Results[0]["original"] == nil || rep.Results[0]["replacement"] == nil || rep.Results[0]["status"] != nil || top["package"] != nil || top["seed"] != nil {
			t.Fatalf("results.json %s", b)
		}
		if filepath.Base(rep.Options.Pkg) != "meter" || rep.Options.Seed != 1 || len(rep.Options.Only) != 1 || !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(rep.Run.ID) || rep.Run.Inputs != "1 source files, 1 oracle files, 0 ordinary test files, 0 authored mutants, seed 1, pool threads; a partial run (--only, --sample, or --diff-base)" {
			t.Fatalf("results.json %s", b)
		}
		partial, err := os.ReadFile(filepath.Join(dir, "results.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var line map[string]any
		if err := json.Unmarshal(partial, &line); err != nil || line["id"] != rep.Results[0]["id"] || line["outcome"] != rep.Results[0]["outcome"] || bytes.Count(partial, []byte("\n")) != 1 {
			t.Fatalf("results.jsonl %s: %v", partial, err)
		}
		ids = append(ids, rep.Run.ID)
	}
	if ids[0] != ids[1] {
		t.Fatalf("run ids %v", ids)
	}
}
