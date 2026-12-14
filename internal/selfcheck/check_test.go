package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
)

func sample() report {
	complete := false
	r := report{Seed: 42, Partial: &complete, Provisional: &complete, Findings: []unit{}, Excluded: map[string]string{}, Killed: 1,
		Baseline: []unit{{Test: "A", Property: "id", Route: "case", Seed: 42, Histories: 1}},
		Results:  []edit{{Source: "x.go", Key: "x.go#f", Operator: "binary-swap", From: ">", To: ">=", Outcome: "killed", Law: "strict", Test: "A", Owners: []string{"A"}, By: []string{"A"}}}}
	r.Evidence.Ran = 1
	return r
}

func TestRejectBadEvidence(t *testing.T) {
	check := func(r report) error { _, err := validate(r, "x.go", []string{"id"}); return err }
	if err := check(sample()); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*report){
		"provisional":  func(r *report) { *r.Provisional = true },
		"finding":      func(r *report) { r.Findings = append(r.Findings, unit{}) },
		"excluded":     func(r *report) { r.Excluded["A"] = "failed" },
		"unowned":      func(r *report) { r.Results[0].Outcome = "unowned" },
		"false credit": func(r *report) { r.Results[0].By = append(r.Results[0].By, "B") },
		"no owner":     func(r *report) { r.Results[0].Owners = nil },
		"no law":       func(r *report) { r.Results[0].Law = "" },
		"no tests":     func(r *report) { r.Baseline = nil },
		"no edits":     func(r *report) { r.Results = nil },
		"random only":  func(r *report) { r.Baseline[0].Route = "random seed" },
		"duplicate":    func(r *report) { r.Results = append(r.Results, r.Results[0]); r.Evidence.Ran++; r.Killed++ },
		"self check":   func(r *report) { r.Baseline[0].Route = "calibration" },
		"no execution": func(r *report) { r.Evidence.Ran = 0 },
	} {
		r := sample()
		change(&r)
		if check(r) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestIncompleteReport(t *testing.T) {
	file := filepath.Join(t.TempDir(), "results.json")
	for _, raw := range []string{"", "{}", `{"seed":42,"partial":true,"provisional":false,"excluded":{},"findings":[],"baseline":[{}],"results":[{}]}`} {
		if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readReport(file); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestCompareByKey(t *testing.T) {
	snapshotOf := func() snapshot {
		r := sample()
		s, err := validate(r, "x.go", []string{"id"})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base := snapshotOf()
	if err := compare(base, snapshotOf(), false); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(snapshot){
		"removed":      func(s snapshot) { delete(s.edits, "x.go#f") },
		"renamed":      func(s snapshot) { s.edits["x.go#g"] = s.edits["x.go#f"]; delete(s.edits, "x.go#f") },
		"replaced":     func(s snapshot) { m := s.edits["x.go#f"]; m.To = "=="; s.edits[m.Key] = m },
		"lost kill":    func(s snapshot) { m := s.edits["x.go#f"]; m.Outcome = "survived"; s.edits[m.Key] = m },
		"lost credit":  func(s snapshot) { m := s.edits["x.go#f"]; m.By = []string{"B"}; s.edits[m.Key] = m },
		"lost owner":   func(s snapshot) { m := s.edits["x.go#f"]; m.Owners = []string{"B"}; s.edits[m.Key] = m },
		"missing test": func(s snapshot) { delete(s.tests, "A") },
		"changed seed": func(s snapshot) { u := s.tests["A"]; u.Seed++; s.tests["A"] = u },
	} {
		head := snapshotOf()
		change(head)
		if compare(base, head, false) == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestRequireBehaviorAndCalibration(t *testing.T) {
	const key = "TestSpend/spending"
	want := campaign{key: {1, 1}}
	records := map[string]evidence.Record{}
	add := func(name string, route evidence.Route, histories int) {
		test := key + "/" + name
		records[test] = evidence.Record{Test: test, Property: "spending", Unit: name, Route: route, Histories: histories, Owns: []string{"quota.go"}}
	}
	add("calibration: determinism", evidence.Calibration, 0)
	add("case: zero", evidence.Case, 1)
	if checkUnits(want, records) == nil {
		t.Fatal("determinism counted as calibration")
	}
	add("calibration: false positive", evidence.Calibration, 0)
	if err := checkUnits(want, records); err != nil {
		t.Fatal(err)
	}
	delete(records, key+"/case: zero")
	if checkUnits(want, records) == nil {
		t.Fatal("calibrations counted as behavior")
	}
}

func TestSelfTestInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "properties.txt")
	for _, input := range []string{"", "TestA/a", "TestA/a 1 0", "TestA/a 1 1\nTestA/a 1 1", "TestA/a 1 1 junk"} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readCampaign(path); err == nil {
			t.Errorf("accepted inventory %q", input)
		}
	}
	base := campaign{"TestA/a": {2, 2}}
	for _, head := range []campaign{{}, {"TestA/a": {1, 2}}, {"TestA/a": {2, 1}}} {
		if head.retains(base) == nil {
			t.Errorf("accepted reduced campaign %v", head)
		}
	}
}
