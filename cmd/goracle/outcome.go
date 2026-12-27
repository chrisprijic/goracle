package main

// outcome is what a check says about a mutant. results.json and the printed
// lines show it as written here.
type outcome string

// What happened to the mutant.
const (
	// outcomeKilled: a law on a repeatable test caught it. The only good
	// result.
	outcomeKilled outcome = "killed"
	// outcomeSurvived: no failure decides it. A class below says why.
	outcomeSurvived outcome = "survived"
	// outcomeUncovered: no property lists this code, and none killed it. A
	// warning, not a gap.
	outcomeUncovered outcome = "uncovered"
	// outcomeUnreached: no owner's test ran this line.
	outcomeUnreached outcome = "unreached"
	// outcomeBlocked: owners that fail without the mutant must be fixed
	// first.
	outcomeBlocked outcome = "blocked"
	// outcomeTimeout: the run passed a time limit before a law caught it.
	outcomeTimeout outcome = "timeout"
	// outcomeCrashed: a test failed or the process died, but broke no law.
	outcomeCrashed outcome = "crashed"
	// outcomeSetupError: the run could not start, or left records missing.
	outcomeSetupError outcome = "setup-error"
	// outcomeDoesNotApply: an authored edit's text was not found exactly
	// once.
	outcomeDoesNotApply outcome = "does-not-apply"

	// Caught, but not in a way that counts as a kill:

	// outcomeRandomOnlyKill: only a random seed caught it, so it may not
	// repeat.
	outcomeRandomOnlyKill outcome = "random-only-kill"
	// outcomeAgreementOnlyKill: only a probe's prediction changed.
	outcomeAgreementOnlyKill outcome = "agreement-only-kill"
	// outcomeUnregisteredKill: the failing test ran on an unknown route, or
	// on another route than its baseline.
	outcomeUnregisteredKill outcome = "unregistered-kill"
	// outcomeFrameworkError: only a calibration, the oracle's self-check,
	// failed.
	outcomeFrameworkError outcome = "framework-error"
)

// Why a mutant survived.
const (
	// classNotJudged: a test saw a different result, but no law rejected it.
	classNotJudged outcome = "not-judged"
	// classNotObserved: the mutant ran, but no test saw a difference.
	classNotObserved outcome = "not-observed"
	// classNotInfected: a swapped comparison gave the same answer every
	// time.
	classNotInfected outcome = "not-infected"
	// classNotDistinguished: no test told the edit apart, and this kind of
	// edit can't show whether it took effect.
	classNotDistinguished outcome = "not-distinguished"
	// classBranchNeverTaken: the condition never went the other way.
	classBranchNeverTaken outcome = "branch-never-taken"
	// classExtraWork: same results, but more operations.
	classExtraWork outcome = "extra-work"
	// classIndeterminate: no reliable test could decide.
	classIndeterminate outcome = "indeterminate"
	// classOutsideAnnotation: only inputs the types rule out would show it.
	classOutsideAnnotation outcome = "outside-annotation"
	// classDeadCode: no input can show the edit.
	classDeadCode outcome = "dead-code"
)
