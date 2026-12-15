// Package route classifies campaign provenance and defines the callback
// a foreign runner receives to register its actual route. It has no imports.
package route

// Route classifies one executed unit. An unknown route earns no mutation credit.
type Route string

const (
	// Case is one enumerated input.
	Case Route = "case"
	// FixedHistory is a single written example or an exact path replay.
	FixedHistory Route = "fixed history"
	// FixedSeed is a campaign using its explicitly declared seed.
	FixedSeed Route = "fixed seed"
	// RandomSeed includes caller-chosen numbers without a fixed declaration.
	RandomSeed Route = "random seed"
	// Calibration judges the oracle and cannot kill a production mutant.
	Calibration Route = "calibration"
)

// Register sets the route in force for the runs that start after it,
// upstream's oracleRoute. Each run keeps the route in force at its start,
// and a failure keeps the route of the run that produced it. Call it
// through Report, which does nothing when no harness supplied one, as
// upstream's oracleRoute does outside a harness.
type Register func(source Route)

// Report calls r when it is non-nil.
func (r Register) Report(source Route) {
	if r != nil {
		r(source)
	}
}

// Parameters is a campaign plan. A value copy retains its private declaration.
// Rebuilding the exported fields alone loses fixed provenance.
type Parameters struct {
	// Seed is the number actually consumed, nil when none was selected. A
	// pointer, because zero is a valid seed.
	Seed *uint64
	// Runs counts the total requested histories, examples included.
	Runs int
	// Path is empty for campaigns and nonempty for single-history replay.
	Path  string
	fixed *uint64
}

// DeclareFixedSeed returns a copy whose Seed is seed and that declares it
// fixed, preserving the other fields. Upstream carries the same declaration
// under a private key, fixedSeedKey, that it does not export.
func (p Parameters) DeclareFixedSeed(seed uint64) Parameters {
	declared := seed
	p.Seed, p.fixed = &seed, &declared
	return p
}

// Route classifies p as upstream's oracleRouteOf does: no seed is a random
// seed, then a path is a fixed history, then a seed equal to the declared
// one is a fixed seed, and anything else is a random seed.
func (p Parameters) Route() Route {
	switch {
	case p.Seed == nil:
		return RandomSeed
	case p.Path != "":
		return FixedHistory
	case p.fixed != nil && *p.Seed == *p.fixed:
		return FixedSeed
	}
	return RandomSeed
}
