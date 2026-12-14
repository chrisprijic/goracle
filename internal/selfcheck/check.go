package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
)

type unit struct {
	Test, Property, Route, Kind, Law, Checkpoint string
	Histories                                    int
	Seed                                         uint64
}

type edit struct {
	Key, Source, Operator, From, To, Outcome, Class, Law, Test string
	Owners, By                                                 []string
}

type report struct {
	Seed                  int
	Partial, Provisional  *bool
	Omitted               []string
	Excluded              map[string]string
	Findings, Baseline    []unit
	Results               []edit
	Killed, Gaps, Unowned int
	Evidence              struct {
		Ran, Reused int
		Mismatches  []string
	}
}

type snapshot struct {
	tests map[string]unit
	edits map[string]edit
}

func readReport(path string) (report, error) {
	var r report
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if r.Seed != 42 || r.Partial == nil || *r.Partial || r.Provisional == nil || len(r.Omitted) > 0 || r.Excluded == nil || r.Findings == nil || len(r.Baseline) == 0 || len(r.Results) == 0 || r.Evidence.Reused != 0 || len(r.Evidence.Mismatches) != 0 {
		return r, fmt.Errorf("incomplete or unexpected report %s", path)
	}
	return r, nil
}

var knownGaps = map[string]string{
	"schedule.go#Scheduler.Drain:if-false:91ab1f05d6246ca78bea:1":   "extra-work",
	"schedule.go#Scheduler.Drain:value-zero:8d8d0bdbe1c701e23bd9:1": "not-distinguished",
}

func validate(r report, source string, properties []string) (snapshot, error) {
	s := snapshot{map[string]unit{}, map[string]edit{}}
	if *r.Provisional || len(r.Findings) != 0 || len(r.Excluded) != 0 || r.Unowned != 0 || r.Evidence.Ran != len(r.Results) {
		return s, fmt.Errorf("provisional, unowned or incomplete results, findings %v, exclusions %v", r.Findings, r.Excluded)
	}
	active := map[string]bool{}
	for _, u := range r.Baseline {
		if _, exists := s.tests[u.Test]; exists || u.Test == "" || u.Kind != "" || !slices.Contains(properties, u.Property) {
			return s, fmt.Errorf("duplicate, failed or unexpected baseline %q", u.Test)
		}
		if u.Route != "calibration" {
			if u.Histories < 1 || !slices.Contains([]string{"case", "fixed history", "fixed seed"}, u.Route) {
				return s, fmt.Errorf("missing fixed evidence %q", u.Test)
			}
			active[u.Property] = true
		}
		s.tests[u.Test] = u
	}
	for _, id := range properties {
		if !active[id] {
			return s, fmt.Errorf("missing property %s", id)
		}
	}
	killed := 0
	for _, m := range r.Results {
		if _, exists := s.edits[m.Key]; exists || m.Source != source || !strings.HasPrefix(m.Key, source+"#") || m.Operator == "" || m.From == "" || m.To == "" && m.Operator != "drop-not" || len(m.Owners) == 0 {
			return s, fmt.Errorf("invalid, duplicate or unowned key %q", m.Key)
		}
		for _, owner := range m.Owners {
			if _, ok := s.tests[owner]; !ok {
				return s, fmt.Errorf("%s unknown owner %s", m.Key, owner)
			}
		}
		if m.Outcome == "killed" {
			for _, test := range m.By {
				if !slices.Contains(m.Owners, test) || s.tests[test].Histories < 1 {
					return s, fmt.Errorf("invalid kill credit %s for %s", test, m.Key)
				}
			}
			if m.Law == "" || m.Class != "" || !slices.Contains(m.By, m.Test) {
				return s, fmt.Errorf("missing behavioral evidence %s", m.Key)
			}
			killed++
		} else if m.Outcome != "survived" || m.Class == "" || knownGaps[m.Key] != m.Class {
			return s, fmt.Errorf("%s unexpected %s %s", m.Key, m.Outcome, m.Class)
		}
		s.edits[m.Key] = m
	}
	if killed == 0 || killed != r.Killed || r.Gaps != len(r.Results)-killed {
		return s, fmt.Errorf("inconsistent totals or no kills")
	}
	return s, nil
}

var initialScheduleKeys = map[string]string{
	"schedule.go#Scheduler.Schedule:binary-swap:d83f7c2408001ee75532:1": "schedule.go#Scheduler.Schedule:binary-swap:f536b18ed71f96bcc4f2:1",
	"schedule.go#Scheduler.Schedule:if-true:d83f7c2408001ee75532:1":     "schedule.go#Scheduler.Schedule:if-true:f536b18ed71f96bcc4f2:1",
	"schedule.go#Scheduler.Schedule:if-false:d83f7c2408001ee75532:1":    "schedule.go#Scheduler.Schedule:if-false:f536b18ed71f96bcc4f2:1",
}

func compare(base, head snapshot, bootstrap bool) error {
	for name, old := range base.tests {
		next, ok := head.tests[name]
		if !ok || next.Property != old.Property || next.Route != old.Route || next.Seed != old.Seed || next.Histories < old.Histories {
			return fmt.Errorf("missing or reduced test %s", name)
		}
	}
	for key, old := range base.edits {
		if replacement, ok := initialScheduleKeys[key]; bootstrap && ok {
			key = replacement
		}
		next, ok := head.edits[key]
		if !ok || old.From != next.From || old.To != next.To || old.Operator != next.Operator {
			return fmt.Errorf("missing or changed mutation %s", key)
		}
		if old.Outcome == "killed" && next.Outcome != "killed" {
			return fmt.Errorf("lost kill %s", key)
		}
		for _, test := range old.By {
			if !slices.Contains(next.By, test) {
				return fmt.Errorf("lost kill by %s on %s", test, key)
			}
		}
		for _, owner := range old.Owners {
			if !slices.Contains(next.Owners, owner) {
				return fmt.Errorf("lost owner %s on %s", owner, key)
			}
		}
	}
	return nil
}
