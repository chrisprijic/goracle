package goracle

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

func (p propertyRun[H, V]) validateLaw() error {
	if strings.TrimSpace(p.ID) == "" || strings.Contains(p.ID, "/") || strings.TrimSpace(p.Law.Name) == "" {
		return fmt.Errorf("a property needs an ID without slashes and a named law")
	}
	if p.Relation != nil {
		if p.Driver == nil || p.Resolve != nil || p.Model != nil || p.ModelWithTrace != nil || p.Check != nil {
			return fmt.Errorf("%s: Relation requires Driver and replaces Model, ModelWithTrace, Resolve and Check", p.ID)
		}
	} else if p.Resolve != nil {
		if p.Driver != nil || p.Model != nil || p.ModelWithTrace != nil {
			return fmt.Errorf("%s: Resolve replaces Model and Driver", p.ID)
		}
	} else if (p.Model == nil) == (p.ModelWithTrace == nil) || p.Driver == nil {
		return fmt.Errorf("%s requires one model and a driver", p.ID)
	}
	if (len(p.Probes) == 0) != (p.Predict == nil) {
		return fmt.Errorf("probe-bound states require Predict and vice versa")
	}
	if p.MaxTimers < 0 || p.Timeout < 0 {
		return fmt.Errorf("negative timer or timeout bound")
	}
	if p.WorkRatio != 0 && (p.WorkRatio < 1 || math.IsNaN(p.WorkRatio) || math.IsInf(p.WorkRatio, 0)) {
		return fmt.Errorf("WorkRatio must be finite and at least 1")
	}
	return nil
}

func (p propertyRun[H, V]) validate() error {
	if err := p.validateLaw(); err != nil {
		return err
	}
	if len(p.Owns) == 0 {
		return fmt.Errorf("%s requires a non-empty Owns list", p.ID)
	}
	for _, entry := range p.Owns {
		if strings.TrimSpace(entry) == "" {
			return fmt.Errorf("empty Owns entry")
		}
	}
	if p.Bases < 0 || p.DrawnBases < 0 {
		return fmt.Errorf("negative construction size")
	}
	if p.Generate == nil {
		if len(p.Cases) == 0 && p.Histories.Runs == 0 {
			return fmt.Errorf("supply Cases, Generate or Histories")
		}
		if len(p.Cases) == 0 && len(p.States)+len(p.Measured)+len(p.Calibrations) != 0 {
			return fmt.Errorf("%s: States, Measured and Calibrations require Histories.Fixed", p.ID)
		}
		if p.Runs != 0 || len(p.Seeds)+len(p.Constructed)+len(p.Probes) != 0 || p.Bases != 0 || p.DrawnBases != 0 {
			return fmt.Errorf("campaign options require Generate")
		}
	} else if p.Runs < 1 {
		return fmt.Errorf("Runs must be positive")
	}
	states := make(map[string]bool)
	for _, state := range slices.Concat(p.States, p.Measured) {
		if state == "" || states[state] {
			return fmt.Errorf("empty or duplicate state %q", state)
		}
		states[state] = true
	}
	names := make(map[string]bool)
	register := func(name string, enters []string) error {
		if name == "" || names[name] {
			return fmt.Errorf("empty or duplicate history %q", name)
		}
		names[name] = true
		for _, s := range enters {
			if !states[s] {
				return fmt.Errorf("%s names undeclared state %q", name, s)
			}
		}
		return nil
	}
	for _, c := range p.Cases {
		if err := register(c.Name, c.Enters); err != nil {
			return err
		}
		if _, err := snapshot(c.History); err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		if p.Accepts != nil && !p.Accepts(c.History) {
			return fmt.Errorf("%s: history outside generator domain", c.Name)
		}
	}
	for _, c := range p.Constructed {
		if c.Name == "generated" {
			return fmt.Errorf("generated is reserved")
		}
		if err := register(c.Name, c.Enters); err != nil {
			return err
		}
		if c.DrawnBases != nil && *c.DrawnBases < 0 {
			return fmt.Errorf("%s: negative drawn bases", c.Name)
		}
		if c.Build == nil {
			return fmt.Errorf("%s needs Build", c.Name)
		}
	}
	for name, probe := range p.Probes {
		if !states[name] || probe == "" {
			return fmt.Errorf("bad probe for state %q", name)
		}
	}
	for state := range p.ProbeHistories {
		if _, ok := p.Probes[state]; !ok {
			return fmt.Errorf("no probe for %q", state)
		}
		binding, err := p.controls(state)
		if err != nil {
			return err
		}
		if !names[binding.Entered] || !names[binding.NotEntered] {
			return fmt.Errorf("unknown probe history for %q", state)
		}
	}
	if p.Generate != nil {
		for _, s := range p.States {
			if !slices.ContainsFunc(p.Constructed, func(c Construction[H]) bool { return slices.Contains(c.Enters, s) }) {
				return fmt.Errorf("no construction declares required state %q", s)
			}
		}
	}
	calibrations := map[string]bool{"determinism": true}
	for _, state := range p.probeStates() {
		for _, v := range []bool{false, true} {
			calibrations[fmt.Sprintf("probe %s forced %t", state, v)] = true
		}
	}
	for _, c := range p.Calibrations {
		if c.Name == "" || calibrations[c.Name] || c.Law == "" || (c.Driver == nil) == (c.Corrupt == nil) {
			return fmt.Errorf("calibration %q needs a unique name, law and exactly one of Driver or Corrupt", c.Name)
		}
		calibrations[c.Name] = true
		if c.Pattern != nil && (c.Pattern.MatchString("") || c.Difference != "") {
			return fmt.Errorf("invalid difference constraint for %q", c.Name)
		}
		if c.Case != "" && !names[c.Case] {
			return fmt.Errorf("calibration %q names unknown history %q", c.Name, c.Case)
		}
	}
	return nil
}
