package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: selfcheck BASE_SHA REPORT_DIR")
	}
	initial, err := os.ReadFile("internal/selfcheck/testdata/bootstrap")
	if err != nil {
		log.Fatal(err)
	}
	bootstrap := os.Args[1] == strings.TrimSpace(string(initial))
	for _, source := range []string{"schedule.go", "quota.go", "find.go", "queryids.go"} {
		base, err := load("base", source, bootstrap)
		if err != nil {
			log.Fatalf("base %s: %v", source, err)
		}
		head, err := load("candidate", source, false)
		if err != nil {
			log.Fatalf("candidate %s: %v", source, err)
		}
		if err := compare(base, head, bootstrap); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("- %s retained %d base mutations. Candidate has %d.\n", source, len(base.edits), len(head.edits))
	}
	if err := checkProperties(os.Args[2], bootstrap); err != nil {
		log.Fatal(err)
	}
	if err := checkRegressions(os.Args[2], bootstrap); err != nil {
		log.Fatal(err)
	}
}

func load(side, source string, bootstrap bool) (snapshot, error) {
	var s snapshot
	r, err := readReport(filepath.Join(os.Args[2], side, source, "results.json"))
	if err != nil {
		return s, err
	}
	properties := map[string][]string{
		"quota.go":    {"spending"},
		"find.go":     {"lookup"},
		"queryids.go": {"empty-array", "reverse-order"},
		"schedule.go": {"queue-model", "cut-order", "step-result"},
	}[source]
	if source == "schedule.go" && !bootstrap {
		properties = append(properties, "first-word", "identity", "route-history", "process-config", "turn-deadline", "saved-example",
			"self.agreement", "self.calibration", "self.campaign-budget", "self.constructed-independence",
			"self.determinism", "self.membership", "self.names", "self.reach",
			"self.registration", "self.replay", "self.replay-config", "self.route",
			"self.seed-log", "self.shrink", "self.timeout", "self.units",
			"self.verdict")
	}
	s, err = validate(r, source, properties)
	if err != nil {
		return s, err
	}
	if source == "schedule.go" {
		if err := scheduler(s, bootstrap); err != nil {
			return s, err
		}
		for _, mode := range []string{"strong", "weak", "sibling"} {
			fixture, err := readReport(filepath.Join(os.Args[2], side, mode, "results.json"))
			if err != nil {
				return s, err
			}
			if err = judge(fixture, mode); err != nil {
				return s, fmt.Errorf("fixture %s: %w", mode, err)
			}
		}
	}
	fmt.Printf("- %s %s killed %d of %d. %d gaps, %d unowned.\n", side, source, r.Killed, len(s.edits), r.Gaps, r.Unowned)
	return s, nil
}

func scheduler(s snapshot, bootstrap bool) error {
	faults := []string{"clamp", "reuse-choice", "two-queues", "last-fallback", "zero-drain", "empty-queue"}
	if !bootstrap {
		faults = append(faults, "space-only")
		for _, name := range []string{"tab", "newline", "nonbreaking_space"} {
			if !slices.Contains(s.edits["schedule.go#authored:space-only"].By, "TestFirstWord/first-word/case:_"+name) {
				return fmt.Errorf("space-only regression missed by %s", name)
			}
		}
	}
	for _, name := range faults {
		m := s.edits["schedule.go#authored:"+name]
		if m.Operator != "authored" || m.Outcome != "killed" {
			return fmt.Errorf("missing scheduler kill %s", name)
		}
	}
	for key := range knownGaps {
		m, ok := s.edits[key]
		if !ok {
			return fmt.Errorf("missing tracked site %s", key)
		}
		fmt.Printf("- %s %s %s\n", key, m.Outcome, m.Class)
	}
	return nil
}

func judge(r report, mode string) error {
	broken := mode == "sibling"
	if *r.Provisional != broken || len(r.Results) != 4 || r.Unowned != 2 || r.Evidence.Ran != 2 || r.Gaps+r.Killed != 2 {
		return fmt.Errorf("wrong report completeness or totals")
	}
	const zero = "TestAllowed/positive/case:_zero"
	type verdict struct{ route, kind string }
	expected := map[string]verdict{zero: {"case", ""}, "TestAllowed/positive/calibration:_determinism": {"calibration", ""}}
	if broken {
		expected["TestAllowed/positive/case:_broken"] = verdict{"case", "violation"}
	}
	for _, b := range r.Baseline {
		want, known := expected[b.Test]
		if !known || b.Property != "positive" || b.Route != want.route || b.Kind != want.kind || b.Route == "case" && (b.Histories != 1 || b.Seed != 42) {
			return fmt.Errorf("unexpected control baseline %+v", b)
		}
		delete(expected, b.Test)
	}
	if len(expected) > 0 {
		return fmt.Errorf("missing control units %v", expected)
	}
	if broken {
		if len(r.Findings) != 1 || len(r.Excluded) != 1 {
			return fmt.Errorf("expected one finding and exclusion")
		}
		f := r.Findings[0]
		if f.Test != "TestAllowed/positive/case:_broken" || f.Kind != "violation" || f.Law != "strict" || f.Checkpoint != "answer" || r.Excluded[f.Test] == "" {
			return fmt.Errorf("wrong finding %+v", f)
		}
	} else if len(r.Findings)+len(r.Excluded) != 0 {
		return fmt.Errorf("unexpected baseline failure")
	}
	want := map[string]string{
		"threshold.go#Allowed:binary-swap:9afcf0f2d651e6e7cc6e:1":   "killed",
		"threshold.go#Allowed:return-zero:9afcf0f2d651e6e7cc6e:1":   "survived/not-distinguished",
		"threshold.go#Unclaimed:binary-swap:50efe83cfeb577d8aa80:1": "unowned",
		"threshold.go#Unclaimed:return-zero:50efe83cfeb577d8aa80:1": "unowned",
	}
	if mode == "weak" {
		want["threshold.go#Allowed:binary-swap:9afcf0f2d651e6e7cc6e:1"] = "survived/not-judged"
	}
	kills := 0
	for _, m := range r.Results {
		got := m.Outcome
		if m.Class != "" {
			got += "/" + m.Class
		}
		if expected, ok := want[m.Key]; !ok || got != expected {
			return fmt.Errorf("%s got %q want %q", m.Key, got, expected)
		}
		delete(want, m.Key)
		if got == "unowned" && len(m.Owners) != 0 || got != "unowned" && !slices.Contains(m.Owners, zero) {
			return fmt.Errorf("wrong control owners for %s", m.Key)
		}
		if got == "killed" {
			kills++
			if m.Law != "strict" || m.Test != zero || !slices.Equal(m.By, []string{zero}) {
				return fmt.Errorf("wrong kill credit %s", m.Test)
			}
		}
	}
	if r.Killed != kills {
		return fmt.Errorf("wrong kill count")
	}
	return nil
}
