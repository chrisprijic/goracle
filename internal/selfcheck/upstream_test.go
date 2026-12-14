package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCoverageMap(t *testing.T) {
	doc, err := os.ReadFile("../../docs/self-oracles.md")
	if err != nil {
		t.Fatal(err)
	}
	campaign, err := readCampaign("testdata/properties.txt")
	if err != nil {
		t.Fatal(err)
	}
	tests := make(map[string]bool)
	for unit := range campaign {
		test, _, _ := strings.Cut(unit, "/")
		tests[test] = true
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(test) + `\b`).Match(doc) {
			t.Errorf("%s has no coverage note", unit)
		}
	}
	name := regexp.MustCompile(`\bTest[A-Za-z0-9_]+\b`)
	var rows []string
	var runtimeOnly int
	for line := range strings.SplitSeq(string(doc), "\n") {
		cols := strings.Split(line, " | ")
		if len(cols) < 3 || !strings.HasPrefix(cols[0], "| `") || !strings.Contains(cols[0], ".test.") {
			continue
		}
		if len(cols) < 4 || cols[2] == "" || cols[3] == "" {
			t.Errorf("missing Go scope: %s", line)
		}
		checks := name.FindAllString(cols[2], -1)
		if cols[2] == "-" {
			runtimeOnly++
		} else if len(checks) == 0 {
			t.Errorf("no Go test for %s", cols[1])
		}
		for _, test := range checks {
			if !tests[test] {
				t.Errorf("unmeasured property %s for %s", test, cols[1])
			}
		}
		rows = append(rows, strings.Trim(cols[0], "| `")+"\t"+strings.Trim(cols[1], "`"))
	}
	if runtimeOnly > 14 {
		t.Errorf("%d runtime-only registrations, expected at most 14", runtimeOnly)
	}
	slices.Sort(rows)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(rows, "\n"))))
	if digest != "49e001eb6c0a1e5c63d326ab934957da6aa82655ad5c19f5295115173b54517c" {
		t.Fatalf("%d file and ID pairs differ from the pinned inventory. Run TestUpstreamInventory with ORACLES_REFERENCE", len(rows))
	}
}

// Two registration loops derive their IDs from arguments. The other IDs
// are literals on the registration, a law descriptor or a named constant.
func TestUpstreamInventory(t *testing.T) {
	root := os.Getenv("ORACLES_REFERENCE")
	if root == "" {
		t.Skip("set ORACLES_REFERENCE to the checkout in docs/port.md")
	}
	head, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(head)) != "ef99779e3cee77c93fa87e4792f38e0084d294ac" {
		t.Fatal("wrong upstream revision")
	}
	if err := exec.Command("git", "-C", root, "diff", "--quiet", "HEAD", "--", "packages").Run(); err != nil {
		t.Fatal("modified reference checkout")
	}
	names, err := exec.Command("git", "-C", root, "ls-files", "packages/*property.test.*", "packages/*-oracle.test.*").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../../docs/self-oracles.md")
	if err != nil {
		t.Fatal(err)
	}
	ids := regexp.MustCompile("(?m)^(?: +id: |const PROPERTY(?:_CENSUS)? = )[`']((?:oracle-gaps[.]|self-oracle[.]|lint[.]|bug-search[.]|bench-)[a-z0-9.-]+)[`']")
	laws := regexp.MustCompile("(?m)^    law: `([a-z ]+)`,")
	delivery := regexp.MustCompile("deliveryOptions[(]`([a-z]+)`")
	files := strings.Fields(string(names))
	seen := map[string]string{}
	for _, file := range files {
		b, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		var keys []string
		for _, m := range ids.FindAllSubmatch(b, -1) {
			keys = append(keys, string(m[1]))
		}
		switch name {
		case "gap-report-declarations-oracle.property.test.mjs":
			_, table, ok := strings.Cut(string(b), "const LAWS = [")
			if !ok {
				t.Fatal("missing declaration laws")
			}
			table, _, _ = strings.Cut(table, "\n]")
			for _, m := range laws.FindAllStringSubmatch(table, -1) {
				keys = append(keys, "oracle-gaps.declarations."+strings.ReplaceAll(m[1], " ", "-"))
			}
		case "gap-report-runtime-source-oracle.property.test.mjs":
			for _, m := range delivery.FindAllSubmatch(b, -1) {
				keys = append(keys, "oracle-gaps.runtime-source-"+string(m[1]))
			}
		}
		if len(keys) == 0 {
			t.Errorf("no registration in %s", file)
		}
		for _, key := range keys {
			if before := seen[key]; before != "" {
				t.Errorf("%s repeated in %s and %s", key, before, file)
			}
			seen[key] = file
			if !strings.Contains(string(doc), "`"+name+"` | `"+key+"` |") {
				t.Errorf("missing %s in %s", key, name)
			}
		}
	}
	t.Logf("%d upstream registrations in %d files", len(seen), len(files))
	if len(seen) != 145 || len(files) != 55 {
		t.Fatal("unexpected upstream inventory")
	}
}

func TestUpstreamLaws(t *testing.T) {
	root := os.Getenv("ORACLES_REFERENCE")
	if root == "" {
		t.Skip("set ORACLES_REFERENCE to the checkout in docs/port.md")
	}
	doc, err := os.ReadFile("../../docs/self-oracles.md")
	if err != nil {
		t.Fatal(err)
	}
	law := regexp.MustCompile("(?m)^ [*] - `([^`]+)`")
	for _, suite := range []struct {
		file, section string
		count         int
	}{
		{"oracle-property-self-oracle.test.ts", "Framework laws", 22},
		{"oracle-replay-command.test.ts", "Guarded replay", 9},
	} {
		b, err := os.ReadFile(filepath.Join(root, "packages/oracles/tests", suite.file))
		if err != nil {
			t.Fatal(err)
		}
		_, tail, found := strings.Cut(string(doc), "### "+suite.section+"\n")
		table, _, _ := strings.Cut(tail, "\n##")
		names := law.FindAllSubmatch(b, -1)
		if !found || len(names) != suite.count {
			t.Fatalf("%s: section found %t, %d upstream laws", suite.file, found, len(names))
		}
		for _, m := range names {
			name := string(m[1])
			if !strings.Contains(table, "\n| `"+name+"` ") {
				t.Errorf("missing %q in %s", name, suite.section)
			}
		}
		t.Logf("%d declared laws in %s", len(names), suite.file)
	}
}
