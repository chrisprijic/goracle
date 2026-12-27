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
	// An audit that judges nothing still says so, and changes no id.
	for _, audit := range []string{"0", "1"} {
		dir := filepath.Join(t.TempDir(), "out")
		var output bytes.Buffer
		args := []string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--only", "meter.go:16:8", "--out", dir}
		if audit == "1" {
			args = append(args, "--audit-reuse", audit)
		}
		if code := runGaps(args, &output, &output); code != 0 {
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
		evidence, _ := json.Marshal(top["evidence"])
		if want := map[string]string{"0": `{"computed":1,"reused":0,"unchanged":0}`, "1": `{"audited":0,"computed":1,"differed":[],"reused":0,"unchanged":0}`}[audit]; string(evidence) != want {
			t.Errorf("--audit-reuse %s: evidence %s", audit, evidence)
		}
		if len(rep.Results) != 1 || rep.Results[0]["original"] == nil || rep.Results[0]["replacement"] == nil || rep.Results[0]["status"] != nil || top["package"] != nil || top["seed"] != nil {
			t.Fatalf("results.json %s", b)
		}
		if filepath.Base(rep.Options.Pkg) != "meter" || rep.Options.Seed != 1 || len(rep.Options.Only) != 1 || !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(rep.Run.ID) || rep.Run.Inputs != "1 source files, 1 oracle files, 0 ordinary test files, 0 authored mutants, seed 1 (drawn), pool threads; a partial run (--only, --sample, or --diff-base)" {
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

// Runs that can judge differently never share an identity: one whose seed
// the check drew and one whose --seed set it, and two whose --diff-base
// named one branch at two commits.
func TestIdentity(t *testing.T) {
	pkg, err := filepath.Abs("../../testdata/threshold")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, o := range []options{
		{seed: 1},
		{seed: 1, explicitSeed: true},
		{seed: 1, diffBase: "main", diffCommit: "1111111"},
		{seed: 1, diffBase: "main", diffCommit: "2222222"},
	} {
		o.pkg, o.sources = pkg, []string{"threshold.go"}
		id, err := (&runner{options: o}).identity(nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		ids[id.ID] = true
	}
	if len(ids) != 4 {
		t.Fatalf("%d identities for 4 runs", len(ids))
	}
}
