package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
)

const inventory = "internal/selfcheck/testdata/properties.txt"

func checkProperties(out string, bootstrap bool) error {
	raw, err := os.ReadFile(inventory)
	if err != nil {
		return err
	}
	want := strings.Fields(string(raw))
	if len(want) == 0 {
		return fmt.Errorf("empty self-test inventory")
	}
	if !bootstrap {
		prior, err := os.ReadFile(filepath.Join(out, "previous", inventory))
		if err != nil {
			return err
		}
		for _, name := range strings.Fields(string(prior)) {
			if !slices.Contains(want, name) {
				return fmt.Errorf("removed self-test %s", name)
			}
		}
	}
	var roots []string
	for _, name := range want {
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

func checkUnits(want []string, records map[string]evidence.Record) error {
	type counts struct{ histories, calibrations int }
	observed := map[string]counts{}
	for _, r := range records {
		prefix, _, found := strings.Cut(r.Test, "/"+r.Property+"/")
		key := prefix + "/" + r.Property
		if !found || r.Kind != "" || len(r.Owns) == 0 || !slices.Contains(want, key) {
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
	for _, key := range want {
		c := observed[key]
		if c.histories == 0 || c.calibrations == 0 {
			return fmt.Errorf("missing histories or calibrations for %s", key)
		}
		fmt.Printf("| %s | %d | %d |\n", key, c.histories, c.calibrations)
	}
	return nil
}
