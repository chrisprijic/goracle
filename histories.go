package goracle

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/internal/protocol"
	"go.ymotongpoo.com/pbt"
)

// Histories selects one source of inputs for a Property.
type Histories[H any] interface {
	plan() historyPlan[H]
}

// EnumeratedHistories checks every input in order. Together they must reach
// every state in States. Measured states are counted without requiring a hit.
type EnumeratedHistories[H any] struct {
	Enumerated       []H
	States, Measured []string
}

// GeneratedHistories draws from a Tape for each fixed seed and one fresh seed.
// Each required state must have a construction that enters it.
type GeneratedHistories[H any] struct {
	Arbitrary         func(*Tape) H
	Runs              int
	FixedSeeds        []uint64
	Fixed             []FixedHistory[H]
	Constructed       []ConstructedHistory[H]
	Bases, DrawnBases int
	States, Measured  []string
	Probes            map[string]string
	Shrink            func(H) []H
	Accepts           func(H) bool
}

// DiscoveryHistories combines fixed histories with optional pbt discovery.
// Only Fixed contributes to replay, calibration, reach and mutation evidence.
type DiscoveryHistories[H any] struct {
	Arbitrary        pbt.Gen[H]
	Runs             int
	FixedSeeds       []uint64
	Fixed            []FixedHistory[H]
	States, Measured []string
}

// The runner uses Fixed for all named inputs. Discovery keeps its seeds
// separate because only Tape campaigns earn mutation credit from seeds.
type historyPlan[H any] struct {
	GeneratedHistories[H]
	enumerated *EnumeratedHistories[H]
	discovery  *DiscoveryHistories[H]
}

func (h EnumeratedHistories[H]) plan() historyPlan[H] {
	return historyPlan[H]{
		enumerated:         &h,
		GeneratedHistories: GeneratedHistories[H]{States: h.States, Measured: h.Measured},
	}
}

func (h GeneratedHistories[H]) plan() historyPlan[H] {
	return historyPlan[H]{GeneratedHistories: h}
}

func (h DiscoveryHistories[H]) plan() historyPlan[H] {
	return historyPlan[H]{
		discovery:          &h,
		GeneratedHistories: GeneratedHistories[H]{States: h.States, Measured: h.Measured},
	}
}

func (p Property[H, V]) newRun() propertyRun[H, V] {
	r := propertyRun[H, V]{Property: p}
	if v := reflect.ValueOf(p.Histories); v.IsValid() && (v.Kind() != reflect.Pointer || !v.IsNil()) {
		r.historyPlan = p.Histories.plan()
	} else {
		r.Histories = nil
	}
	return r
}

func (p *propertyRun[H, V]) prepareHistories() error {
	switch {
	case p.Histories == nil:
		return fmt.Errorf("%s: supply EnumeratedHistories, GeneratedHistories or DiscoveryHistories", p.ID)
	case p.enumerated != nil:
		inputs := p.enumerated.Enumerated
		if len(inputs) == 0 {
			return fmt.Errorf("%s: Enumerated requires at least one history", p.ID)
		}
		p.Fixed = make([]FixedHistory[H], len(inputs))
		for i, history := range inputs {
			p.Fixed[i].History = history
		}
	case p.discovery != nil:
		h := p.discovery
		if reflect.ValueOf(h.Arbitrary).IsZero() {
			if h.Runs != 0 || len(h.FixedSeeds) > 0 || len(h.Fixed) == 0 {
				return fmt.Errorf("%s: DiscoveryHistories requires Arbitrary for discovery or Fixed alone", p.ID)
			}
		} else if h.Runs < 1 {
			return fmt.Errorf("%s: DiscoveryHistories.Runs must be positive", p.ID)
		}
		if len(h.Fixed) == 0 && len(h.States)+len(h.Measured)+len(p.Calibrations) != 0 {
			return fmt.Errorf("%s: States, Measured and Calibrations require DiscoveryHistories.Fixed", p.ID)
		}
		p.Fixed = slices.Clone(h.Fixed)
	default:
		if p.Arbitrary == nil {
			return fmt.Errorf("%s: GeneratedHistories requires Arbitrary", p.ID)
		}
		if p.Runs < 1 {
			return fmt.Errorf("%s: GeneratedHistories.Runs must be positive", p.ID)
		}
		return nil
	}
	for i, c := range p.Fixed {
		if p.Label != nil {
			p.Fixed[i].Name = p.Label(c.History)
		} else if c.Name == "" {
			p.Fixed[i].Name = display(c.History)
		}
	}
	return nil
}

func (p propertyRun[H, V]) discover(t *testing.T, cfg RunConfig) {
	t.Run("discovery", func(t *testing.T) {
		params, err := cfg.Parameters(p.ID, p.discovery.Runs)
		if err != nil {
			t.Fatal(err)
		}
		search := func(name string, seed uint64) {
			t.Run(name, func(t *testing.T) {
				t.Logf("%s=%d, %d checks", protocol.SeedTag, seed, params.Runs)
				p.checkSeed(t, seed, params.Runs)
			})
		}
		for _, seed := range p.discovery.FixedSeeds {
			search(fmt.Sprintf("fixed seed %d", seed), seed)
		}
		search("random seed", params.Seed)
	})
}

func (p propertyRun[H, V]) checkSeed(t *testing.T, seed uint64, runs int) {
	var oracleErr *Failure
	pbt.Check(t, pbt.ForAll(p.discovery.Arbitrary, func(pt *pbt.T, h H) {
		f := p.runOne(h, nil, nil).failure
		if f == nil {
			return
		}
		pt.Signature(fingerprint(f))
		pt.Error(f)
		// pbt reports only the shrunk failure and drops other failures seen while shrinking.
		if oracleErr == nil && (f.Kind != LawViolation || f.Cause != nil) {
			oracleErr = f
		}
		if f.Kind != LawViolation {
			return
		}
		// Generator cleanup runs before OnFail and may reuse the history's memory.
		history, err := snapshot(h)
		if err != nil {
			t.Error(err)
			return
		}
		pt.OnFail(func() {
			t.Logf("Fixed case %q, history %#v", f.Law+" at "+f.Checkpoint, history)
		})
	}), pbt.Seed(seed), pbt.Checks(runs), pbt.Budget(0), pbt.MaxFailures(1))
	if oracleErr != nil {
		t.Errorf("oracle error during discovery: %v", oracleErr)
	}
}
