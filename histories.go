package goracle

import "github.com/chrisprijic/goracle/gen"

// Histories is the choice between Enumerated[H] and Generated[H]. A
// non-nil pointer to either is accepted too. The runner rejects a nil
// interface, a typed nil pointer, and any other type that satisfies the
// interface, such as a struct embedding a source, before calling a method.
type Histories[H any] interface{ histories(H) }

// Enumerated is every legal history in a fixed order; upstream's array
// shorthand is Enumerated[H]{Cases: xs}. Each case runs as its own unit,
// named by the property's Label. When the source declares states, a reach
// unit after the cases fails when no case entered a required state and
// prints "<id> enumerated reach {...}" otherwise. The calibration units
// follow, then a determinism unit that records the cases at indices 0, s,
// 2s, ... twice, where s is max(1, ceil(n/8)).
//
// With States and Measured both nil the domain is open: a case may report
// any state. A non-nil slice, even an empty one, closes it, so a reached
// state outside States and Measured fails as undeclared.
type Enumerated[H any] struct {
	// Cases holds the histories. Each must be data. An empty list is legal,
	// as upstream: it registers no case unit, and a reach unit then fails
	// for each required state. Cases never shrink and need no take-back.
	Cases []H
	// States names the required states: some case must enter each one.
	States []string
	// Measured names states that are counted but not required.
	Measured []string
}

func (Enumerated[H]) histories(H) {}

// Generated draws histories from one grammar. It registers one campaign per
// fixed seed, then one random campaign at the registration's run seed. Each
// campaign has one unit per constructed history, in declaration order, then
// "generated":
//
//	fixed seed N: <constructed>   random seed: <constructed>
//	fixed seed N: generated       random seed: generated
//
// Then "fixed history: <name>" per fixed history, "calibration: <name>" per
// authored calibration and per probe polarity, and determinism units that
// record one history twice each: "determinism: fixed history: <name>",
// "determinism: constructed history: <name>" for the first base at the first
// fixed seed (or 0), and "determinism: generated 0" to "2" at that seed.
//
// With States and Measured both nil the domain is open; a non-nil slice,
// even an empty one, closes it.
type Generated[H any] struct {
	// Arbitrary draws every history of this source and shrinks it. Fixed and
	// constructed histories must be data it can take back. A draw need not
	// be data, as upstream permits for generated histories: such a history
	// is borrowed and read-only by contract, never copied, printed without
	// calling its methods, and replayed by seed and path but never saved as
	// a value. A draw past the codec's limits fails its unit as setup with
	// the limit error. The zero Arbitrary is rejected.
	Arbitrary gen.Arbitrary[H]
	// Runs is each campaign's base count of generated draws, before the runs
	// multiplier. It must be at least 1. Go cannot tell 0 from a field left
	// out, and upstream requires the field. Run reads it, and RunOne does
	// not.
	Runs int
	// FixedSeeds are the seeds of the fixed-seed campaigns, in order. A
	// repeated seed repeats unit names and is rejected. Lint requires
	// literal numbers: a seed drawn at run time is a random seed.
	FixedSeeds []uint64
	// Fixed contains named regressions, each run once as its own unit.
	Fixed []FixedHistory[H]
	// Constructed contains named streams of histories built to reach the
	// required states. Construction k (its zero-based index) draws its bases
	// at the campaign seed plus k, so inserting a construction before
	// another moves that one's bases; appending moves none.
	Constructed []ConstructedHistory[H]
	// Bases is how many bases each constructed history runs per campaign,
	// positions 0 to Bases-1 of the stream at the campaign seed plus k. Zero
	// means five. The runs multiplier does not scale it.
	Bases int
	// DrawnBases is how many more bases each constructed history runs per
	// campaign: positions Bases to Bases+DrawnBases-1 of the stream at the
	// run seed plus k. Nonnegative; zero by default.
	DrawnBases int
	// States are the required states. Some construction must name each one,
	// and with a declared domain a construction names only these.
	States []State
	// Measured states are counted but not required. A construction cannot
	// name one; a fixed history may.
	Measured []State
}

func (Generated[H]) histories(H) {}

// FixedHistory is a named member of the generated grammar, such as a
// regression. Its unit "fixed history: <name>" runs it once and never
// shrinks it. It must be data that the arbitrary can take back.
type FixedHistory[H any] struct {
	// Name is unique among fixed histories.
	Name string
	// History is the value, taken back through the source's arbitrary.
	History H
	// Enters lists states this history's run must enter, checked after a
	// passing verdict. It may name required or measured states.
	Enters []string
}

// ConstructedHistory is built from each drawn base so that it reaches the
// states the laws need. Every campaign runs it in its own unit over its
// bases. Each built history is taken back through the arbitrary and shrinks
// like a drawn one. The Enters obligation belongs to the original built
// history only: a smaller history that fails the same law is a valid shrink
// even when it no longer enters those states.
type ConstructedHistory[H any] struct {
	// Name names the stream's units. It is unique among constructions and
	// not "generated".
	Name string
	// Enters names required states each original built history must enter.
	Enters []string
	// Build returns the history for a copy of one base. It is pure and
	// deterministic, and runs when the property is collected too, on the
	// first base at the first fixed seed or seed zero. Every built history
	// must be data that the arbitrary takes back. Required.
	Build func(base H) H
	// DrawnBases replaces the source's DrawnBases for this stream when set.
	// A pointer, because an explicit zero overrides a nonzero source value.
	DrawnBases *int
}

// State declares a generated state: required in Generated.States or counted
// in Generated.Measured.
type State struct {
	// Name names the state. A repeated name is legal, as upstream: the
	// state keeps the slot of its first declaration with a Probe and takes
	// the Probe and Histories of its last one; a later declaration without
	// a Probe changes neither, and the state is required when any
	// declaration of the name is in States.
	Name string
	// Probe optionally binds the state to the production probe that marks
	// it, written "package#name". The state then counts as reached only
	// where Predict and the probe's entry agree, and two calibration units
	// force the probe each way; each control passes when the verdict's law
	// is "reach agreement", whatever its checkpoint. The runner's own
	// agreement verdict uses checkpoint "states".
	Probe string
	// Histories binds the clean premises of the two forced controls and
	// needs a Probe. Its zero value leaves both controls unbound, and they
	// search candidates as upstream's transitional search does, with one
	// warning per property ID per process.
	Histories ProbeHistories
}

// ProbeHistories selects the clean histories of a probe's forced controls.
// Both selectors zero means unbound. Otherwise NotEntered is required.
type ProbeHistories struct {
	// Entered is the clean history that enters the state, for the "forced
	// not entered" control. Zero selects the one construction that names
	// the state, and is rejected when there is not exactly one.
	Entered Selector
	// NotEntered is the clean history that does not enter the state, for
	// the "forced entered" control.
	NotEntered Selector
}

// Selector binds one existing history of the property's source, for a
// calibration or a probe control. Its zero value is unbound. Build one with
// Fixed, Constructed, At or Labeled.
type Selector struct {
	kind  selection
	name  string
	index int
}

type selection uint8

const (
	unbound selection = iota
	fixed
	constructed
	indexed
	labeled
)

// Fixed selects the fixed history of a generated source named name.
func Fixed(name string) Selector { return Selector{kind: fixed, name: name} }

// Constructed selects the construction named name of a generated source.
// It builds one history from draw 0 of the stream seeded by FNV-1a over the
// property ID, a NUL and the calibration's name, so the choice is stable
// however the lists change.
func Constructed(name string) Selector { return Selector{kind: constructed, name: name} }

// At selects the enumerated case at a zero-based index.
func At(index int) Selector { return Selector{kind: indexed, index: index} }

// Labeled selects the one enumerated case whose unit name is label.
func Labeled(label string) Selector { return Selector{kind: labeled, name: label} }
