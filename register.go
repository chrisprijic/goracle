package goracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/route"
)

// collect checks p in upstream's order and builds its units. The first
// problem decides.
func (p ResolvedProperty[H, P, E]) collect(col *collection, as reflect.Type) (*registration, error) {
	if as != reflect.TypeFor[ResolvedProperty[H, P, E]]() && as != reflect.TypeFor[*ResolvedProperty[H, P, E]]() {
		return nil, fmt.Errorf("goracle: unknown declaration %v", as)
	}
	if err := col.declare(p.ID, p.Owns); err != nil {
		return nil, err
	}
	if r := p.Work.Ratio; r != 0 && !(r >= 1 && r <= math.MaxFloat64) {
		return nil, fmt.Errorf("%s: Work.Ratio must be zero or a finite number of at least 1, the most work a mutant may do as a multiple of the unmodified code's; it is %v", p.ID, r)
	}
	c, err := p.compile()
	if err != nil {
		return nil, err
	}
	var histories any
	if c.cases != nil {
		histories = len(c.cases.Cases)
	} else {
		histories = map[string]int{"runs": c.grammar.Runs}
	}
	if err := col.manifest(manifestLine{ID: p.ID, Authority: p.Law.Authority, Owns: p.Owns, Histories: histories}); err != nil {
		return nil, err
	}
	var units []unit
	if c.cases != nil {
		units, err = c.enumeratedUnits(col)
	} else {
		units, err = c.generatedUnits(col)
	}
	if err != nil {
		return nil, err
	}
	if err := distinct(p.ID, units, p.Label == nil); err != nil {
		return nil, err
	}
	if err := c.selectReplay(col, units); err != nil {
		return nil, err
	}
	record := evidence.Record{
		Key: evidence.Key{File: col.file}, Prefix: col.prefix, Property: p.ID, Owns: p.Owns, Comparison: "contract",
		Authority: p.Law.Authority, Statement: p.Law.Statement, Limits: p.Law.Limits,
		Ratio: uint64(math.Round(p.Work.Ratio * 100)),
	}
	return &registration{id: p.ID, timeout: p.Timeout, units: units, record: record}, nil
}

// declare checks a declaration's ID and Owns in upstream's order and claims
// the ID's subtest name.
func (col *collection) declare(id string, owns []string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("goracle: a property has the blank ID %q, which no replay can select. Give it an ID", id)
	}
	if err := col.config.CheckRegistered(id); err != nil {
		return err
	}
	if prev, ok := col.claimed(id); ok {
		return fmt.Errorf("%s: %q already runs as the subtest %s of %s. An ID names one law in its test; give this law its own ID", id, prev, final(id), col.t.Name())
	}
	col.ids[final(id)] = id
	if len(owns) == 0 {
		return fmt.Errorf("%s: Owns must be a non-empty list of the production files or declarations this oracle answers for", id)
	}
	return nil
}

// distinct fails when two units of the declaration id run as one subtest.
// unlabeled says that the property has no Label, so nobody chose the names of
// its cases.
func distinct(id string, units []unit, unlabeled bool) error {
	seen := make(map[string]string, len(units))
	for _, u := range units {
		if prev, ok := seen[final(u.raw)]; ok {
			fix := "Rename one of them"
			switch {
			case !unlabeled || u.route != route.Case:
			case prev == u.raw:
				fix = "Remove one of them"
			default:
				fix = "Give the property a Label that names them apart"
			}
			return fmt.Errorf("%s: units %q and %q both run as the subtest %s. %s", id, prev, u.raw, final(u.raw), fix)
		}
		seen[final(u.raw)] = u.raw
	}
	return nil
}

// manifestLine is one declaration in the manifest of a collect-only run,
// as upstream's recordRegistration writes it, with the test and Owns beside
// it. Histories counts a property's cases, or holds a generated source's
// runs before the multiplier. A custom declaration lists its units instead.
type manifestLine struct {
	ID        string       `json:"id"`
	File      string       `json:"file"`
	Test      string       `json:"test"`
	Authority string       `json:"authority"`
	Owns      []string     `json:"owns"`
	Histories any          `json:"histories,omitempty"`
	Units     []manifested `json:"units,omitempty"`
}

// manifested is one unit of a custom declaration in the manifest.
type manifested struct {
	Name  string `json:"name"`
	Fault string `json:"fault"`
}

// manifest appends line to the manifest of a collect-only run.
func (col *collection) manifest(line manifestLine) error {
	if col.config.manifest == "" {
		return nil
	}
	line.File, line.Test = col.file, col.t.Name()
	if err := appendJSON(col.config.manifest, line); err != nil {
		return fmt.Errorf("%s: %s: %w", line.ID, protocol.Manifest, err)
	}
	return nil
}

// appendJSON appends v to the file at path as one line of JSON.
func appendJSON(path string, v any) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(v), f.Close())
}

// selectReplay keeps only the unit a saved token or a path replay selects.
// A token selects the unit it names by test, file, property and raw name,
// and a token that names this property but none of its units fails. The
// token of a case replays on the case route, and any other token on the
// fixed history route. A path replay checks its unit last, as upstream's
// assertReplayUnit does. A path replay of another property skips every
// unit. A path replay of an enumerated property skips them too: it has no
// random unit to replay.
func (p *property[H, P, E]) selectReplay(col *collection, units []unit) error {
	if s := col.config.saved; s != nil {
		targeted := s.Test == col.t.Name() && s.File == col.file && s.Property == p.spec.ID
		if targeted && !slices.ContainsFunc(units, func(u unit) bool { return u.raw == s.Unit }) {
			return fmt.Errorf("%s: %s names the unit %q, which this property does not run", p.spec.ID, protocol.Replay, s.Unit)
		}
		for i := range units {
			units[i].run = nil
			if targeted && units[i].raw == s.Unit {
				units[i].run = col.witnessed(func(_ *testing.T, u *unitState) error { return p.replaySaved(u, s) })
				if units[i].route != route.Case {
					units[i].route = route.FixedHistory
				}
			}
		}
		return nil
	}
	config := col.config
	r := config.replay
	if r.Path == "" {
		return nil
	}
	unitName, pathName := config.prefix.Name(protocol.Unit), config.prefix.Name(protocol.Path)
	targeted := r.Property == p.spec.ID
	var random []string
	for _, u := range units {
		if u.replay != nil {
			random = append(random, fmt.Sprintf("%q", u.raw))
		}
	}
	switch {
	case targeted && p.cases != nil && r.Unit != nil:
		return fmt.Errorf("%s: %s names %q, but an enumerated source has no random units to replay", p.spec.ID, unitName, *r.Unit)
	case targeted && p.grammar != nil && r.Unit == nil:
		return fmt.Errorf("%s: %s of a generated source requires %s, the random unit whose path it replays: one of %s. A failing unit's Replay line prints it", p.spec.ID, pathName, unitName, strings.Join(random, ", "))
	case targeted && p.grammar != nil && !slices.ContainsFunc(units, func(u unit) bool { return u.replay != nil && u.raw == *r.Unit }):
		return fmt.Errorf("%s: %s names %q, which is no random unit of this property; its random units are %s", p.spec.ID, unitName, *r.Unit, strings.Join(random, ", "))
	}
	for i := range units {
		u := &units[i]
		if targeted && u.replay != nil && u.raw == *r.Unit {
			u.run, u.route = col.witnessed(u.replay), route.FixedHistory
		} else {
			u.run = nil
		}
	}
	return nil
}

// claimed reports the raw ID that already holds raw's final name, in this
// Run call or an earlier one on the same test.
func (col *collection) claimed(raw string) (string, bool) {
	if prev, ok := col.ids[final(raw)]; ok {
		return prev, true
	}
	return claimedBefore(col.t, raw)
}
