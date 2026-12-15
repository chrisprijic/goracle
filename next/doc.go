// Package goracle checks recorded public behavior against independent models.
// It is the Go port of TanStack Oracles.
//
// A property holds the parts of one oracle, each with one job:
//
//   - Law states the promise, its authority and its limits.
//   - Histories is the source of histories: Enumerated runs every case,
//     Generated draws from a gen.Arbitrary with fixed seeds, fixed
//     histories and constructed histories.
//   - Resolve turns a history into the plan of concrete actions.
//   - Model gives the expected answer of a plan without production. The
//     answer may be a trace, an allowed set, a relation or any other value.
//   - Driver runs one plan through production and records observations.
//     Its error decides only when no recorded checkpoint already violates
//     the law, so it cannot decide a verdict by itself.
//   - Check compares the observations with the answer and returns a
//     *Violation, or nil to pass.
//   - Calibrations name wrong answers the check must reject.
//
// Production code imports only goracle/probe, and a foreign runner's
// production code imports only goracle/route. Test code imports goracle and
// goracle/gen.
//
// Terms follow upstream's glossary: history, plan, trace, observation,
// checkpoint, check, violation, calibration, campaign, unit, reach, declared
// state, measured state, constructed history, fixed history, state probe.
package goracle
