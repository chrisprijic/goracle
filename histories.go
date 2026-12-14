package goracle

import (
	"fmt"
	"reflect"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// Histories combines fixed cases with optional pbt discovery.
// Set Arbitrary and a positive Runs to check each fixed seed and one fresh seed.
// Replay, calibration, reach and mutation evidence use only Fixed cases.
type Histories[H any] struct {
	Arbitrary  pbt.Gen[H]
	Runs       int
	FixedSeeds []uint64
	Fixed      []Case[H]
}

func (p Property[H, V]) newRun() propertyRun[H, V] {
	return propertyRun[H, V]{Property: p}
}

func (p *propertyRun[H, V]) prepareHistories() error {
	h := p.Histories
	if reflect.ValueOf(h.Arbitrary).IsZero() {
		if h.Runs != 0 || len(h.FixedSeeds) > 0 {
			return fmt.Errorf("%s: Histories.Runs and FixedSeeds require Arbitrary", p.ID)
		}
		if len(h.Fixed) == 0 {
			return nil
		}
	} else if h.Runs < 1 {
		return fmt.Errorf("%s: Histories.Runs must be positive", p.ID)
	}
	if p.Generate != nil || len(p.Cases) > 0 || p.Shrink != nil || p.Accepts != nil {
		return fmt.Errorf("%s: Histories replaces Cases, Generate, Shrink and Accepts", p.ID)
	}
	p.Cases = h.Fixed
	return nil
}

func (p propertyRun[H, V]) discover(t *testing.T, cfg RunConfig) {
	t.Run("discovery", func(t *testing.T) {
		params, err := cfg.Parameters(p.ID, p.Histories.Runs)
		if err != nil {
			t.Fatal(err)
		}
		search := func(name string, seed uint64) {
			t.Run(name, func(t *testing.T) {
				t.Logf("GORACLE_SEED=%d, %d checks", seed, params.Runs)
				p.checkSeed(t, seed, params.Runs)
			})
		}
		for _, seed := range p.Histories.FixedSeeds {
			search(fmt.Sprintf("fixed seed %d", seed), seed)
		}
		search("random seed", params.Seed)
	})
}

func (p propertyRun[H, V]) checkSeed(t *testing.T, seed uint64, runs int) {
	var oracleErr *Failure
	pbt.Check(t, pbt.ForAll(p.Histories.Arbitrary, func(pt *pbt.T, h H) {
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
