package goracle

import "regexp"

// Calibration is a fault and the law that must reject it. It runs as the
// unit "calibration: <name>".
//
// With a History, the calibration runs that history directly: the clean run
// must record without a driver error, pass, and enter the history's named
// states; the fault must apply; and the check must then report Law, with a
// difference that Difference matches when it is set.
//
// Without a History, the unit searches candidates in upstream's order: the
// cases, or the fixed histories, one built history per construction, and
// 100 draws at the first fixed seed. A candidate whose clean run has a
// driver error or a violation is skipped; a build, resolve, recording,
// judgment or mutant execution error fails the unit. A corruption is applied
// before eligibility is checked and is skipped where it does not apply; on
// the first applicable candidate with a passing clean run its result is
// checked as data and judged, and that judgment decides. A mutant that
// passes moves on, and one that reports another law or difference moves on
// with a note; the first rejection passes, and a unit that finds none prints
// the first three notes. Each property ID with unbound calibrations prints
// one warning per process to stderr.
type Calibration[P any] struct {
	// Name names the unit "calibration: <Name>", which must not collide
	// with another unit of the property after Go's name rewriting.
	Name string
	// Law is the law the check must report, compared with the violation's
	// law after the checkpoint default. The checkpoint itself is not
	// compared. Lint requires it nonempty; an empty Law can never match.
	Law string
	// History selects the premise. Its zero value enables candidate search.
	History Selector
	// Fault is the wrong answer, built by Corrupt or Mutant. Its zero value
	// is rejected.
	Fault Fault[P]
	// Difference, when set, must match the violation's difference with Go's
	// regexp (RE2) syntax. Use Contains for literal text and \A(?:...) to
	// anchor at the start; a bare ^ changes meaning under (?m). A pattern
	// that matches the empty difference is rejected.
	Difference *regexp.Regexp
}

// Fault is exactly one corruption or one mutant driver. Its fields are
// private, so a value cannot hold both.
type Fault[P any] struct {
	corrupt func(Trace, P) (Trace, bool)
	driver  Driver[P]
}

// Corrupt builds a fault that changes a copy of the clean trace, given the
// clean plan, and is judged with the clean run's probe record. It returns
// false when the corruption does not apply to this plan. A nil trace with
// true deletes every observation. Every value it returns must be data.
func Corrupt[P any](change func(trace Trace, plan P) (Trace, bool)) Fault[P] {
	return Fault[P]{corrupt: change}
}

// Mutant builds a fault that runs driver, such as production configured
// wrongly, in place of the property's driver on a freshly built and
// resolved history, ranked as any execution is.
func Mutant[P any](driver Driver[P]) Fault[P] { return Fault[P]{driver: driver} }

// Contains returns a pattern that matches text literally. Empty text yields
// a pattern the runner rejects.
func Contains(text string) *regexp.Regexp { return regexp.MustCompile(regexp.QuoteMeta(text)) }
