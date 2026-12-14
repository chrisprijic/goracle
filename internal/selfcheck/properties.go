package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
)

const inventory = "internal/selfcheck/testdata/properties.txt"

type counts struct{ histories, calibrations int }
type campaign map[string]counts

func readCampaign(path string) (campaign, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := campaign{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var key string
		var min counts
		if _, err := fmt.Sscan(line, &key, &min.histories, &min.calibrations); err != nil || len(strings.Fields(line)) != 3 || min.histories < 1 || min.calibrations < 1 || !strings.Contains(key, "/") || c[key].histories != 0 {
			return nil, fmt.Errorf("invalid or duplicate property in %s: %q", path, line)
		}
		c[key] = min
	}
	return c, nil
}

func (c campaign) retains(base campaign) error {
	for name, old := range base {
		next := c[name]
		if next.histories < old.histories || next.calibrations < old.calibrations {
			return fmt.Errorf("missing or reduced self-test %s: got %d histories and %d calibrations, require %d and %d", name, next.histories, next.calibrations, old.histories, old.calibrations)
		}
	}
	return nil
}

func checkProperties(out string, bootstrap bool) error {
	want, err := readCampaign(inventory)
	if err != nil {
		return err
	}
	if !bootstrap {
		prior, err := readCampaign(filepath.Join(out, "previous", inventory))
		if err != nil {
			return err
		}
		if err := want.retains(prior); err != nil {
			return err
		}
	}
	var roots []string
	for name := range want {
		root, _, _ := strings.Cut(name, "/")
		roots = append(roots, regexp.QuoteMeta(root))
	}
	dir := filepath.Join(out, "records")
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	cmd := exec.Command("go", "test", "-count=1", "-run", "^("+strings.Join(roots, "|")+")$", "./...")
	cmd.Env = append(os.Environ(), "ORACLE_SEED=42", evidence.Dir+"="+dir)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("self-test campaign: %w\n%s", err, b)
	}
	records, err := evidence.Read(dir)
	if err != nil {
		return err
	}
	return checkUnits(want, records)
}

func checkUnits(want campaign, records map[string]evidence.Record) error {
	observed := campaign{}
	for _, r := range records {
		prefix, _, found := strings.Cut(r.Test, "/"+r.Property+"/")
		key := prefix + "/" + r.Property
		if !found || r.Kind != "" || len(r.Owns) == 0 || want[key].histories == 0 {
			return fmt.Errorf("unexpected evidence %q (%s)", r.Test, r.Kind)
		}
		c := observed[key]
		switch r.Route {
		case evidence.Calibration:
			if strings.HasPrefix(r.Unit, "calibration: ") && !strings.HasPrefix(r.Unit, "calibration: determinism") {
				c.calibrations++
			}
		case evidence.Case, evidence.FixedHistory, evidence.FixedSeed:
			c.histories += r.Histories
		default:
			return fmt.Errorf("unexpected route %q for %s", r.Route, r.Test)
		}
		observed[key] = c
	}
	fmt.Println("\n| Property | Histories | Calibrations |\n|---|---:|---:|")
	for _, key := range slices.Sorted(maps.Keys(want)) {
		c := observed[key]
		fmt.Printf("| %s | %d | %d |\n", key, c.histories, c.calibrations)
	}
	return observed.retains(want)
}
