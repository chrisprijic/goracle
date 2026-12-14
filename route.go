package goracle

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// Route identifies which source actually ran the test.
type Route = evidence.Route

const (
	CaseRoute         = evidence.Case
	FixedHistoryRoute = evidence.FixedHistory
	FixedSeedRoute    = evidence.FixedSeed
	RandomSeedRoute   = evidence.RandomSeed
	CalibrationRoute  = evidence.Calibration
)

type Parameters struct {
	Seed  uint64
	Runs  int
	Path  string
	fixed *uint64
}

func FixedSeed(seed uint64) Parameters { return Parameters{Seed: seed, fixed: &seed} }

func (p Parameters) Route() Route {
	if p.Path != "" {
		return FixedHistoryRoute
	}
	if p.fixed != nil && p.Seed == *p.fixed {
		return FixedSeedRoute
	}
	return RandomSeedRoute
}

// Parameters returns one campaign's seed, size and optional replay path.
// Only a seed selected by the process environment carries fixed provenance.
func (r RunConfig) Parameters(id string, base int) (Parameters, error) {
	n, err := r.Runs(base)
	if err != nil {
		return Parameters{}, err
	}
	if r.Skips(id) {
		return Parameters{}, fmt.Errorf("replay selected %q instead of %q", r.Property, id)
	}
	p := Parameters{Runs: n, Path: r.Path, Seed: rand.Uint64()}
	if r.Seed != nil {
		p.Seed = *r.Seed
		p.fixed = r.fixed
	}
	return p, nil
}

// WithFixedHistories adds examples ahead of a campaign's random draws.
func WithFixedHistories[H any](p Parameters, histories []H) (Parameters, []H) {
	if p.Path == "" {
		p.Runs += len(histories)
	}
	return p, slices.Clone(histories)
}

func (r RunConfig) ReplayRequested() bool { return r.Path != "" }
func (r RunConfig) SkipsCalibration(id, fault string) bool {
	return r.Skips(id) || r.Path != "" && r.Calibration != fault
}

func AssertRegistered(id string) error {
	_, err := configFor(id)
	return err
}
