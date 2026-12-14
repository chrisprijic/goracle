package goracle

import (
	"errors"
	"fmt"
)

type CheckpointFailure struct {
	Law, Checkpoint string
	Cause           error
}

func (f *CheckpointFailure) Error() string {
	return fmt.Sprintf("%s at %s: %v", f.Law, f.Checkpoint, f.Cause)
}
func (f *CheckpointFailure) Unwrap() error { return f.Cause }

// AtCheckpoint marks the comparison that must keep failing while reducing a history.
func AtCheckpoint(law, checkpoint string, compare func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v", v)
		}
		if err != nil {
			err = &CheckpointFailure{law, checkpoint, err}
		}
	}()
	return compare()
}

type FailureEvidence struct {
	Fingerprint, Trace string
	Err                error
}

type FailureReport struct {
	Original, Reduced FailureEvidence
	NonReproducing    []FailureEvidence
}

func (r *FailureReport) Error() string {
	return fmt.Sprintf("original %s: %s, reduced: %s (%d different failures)", r.Original.Fingerprint, r.Original.Trace, r.Reduced.Trace, len(r.NonReproducing))
}
func (r *FailureReport) Unwrap() []error {
	errs := []error{r.Original.Err, r.Reduced.Err}
	for _, e := range r.NonReproducing {
		errs = append(errs, e.Err)
	}
	return errs
}

func fingerprint(err error) string {
	if many, ok := err.(interface{ Unwrap() []error }); ok && len(many.Unwrap()) != 0 {
		return fingerprint(many.Unwrap()[0])
	}
	var marked *CheckpointFailure
	var f *Failure
	switch {
	case errors.As(err, &f) && f.Kind == LawViolation:
		return fmt.Sprintf("law %q checkpoint %q", f.Law, f.Checkpoint)
	case errors.As(err, &marked):
		return fmt.Sprintf("comparison %q checkpoint %q", marked.Law, marked.Checkpoint)
	default:
		return fmt.Sprintf("%T %s", err, err)
	}
}

// Record returns true only for the original failure or a matching reduction.
// The first error in a joined error determines the fingerprint.
func (r *FailureReport) Record(trace string, err error) bool {
	if err == nil {
		return false
	}
	e := FailureEvidence{fingerprint(err), trace, err}
	if r.Original.Err == nil {
		r.Original = e
	}
	if r.Original.Fingerprint != e.Fingerprint {
		r.NonReproducing = append(r.NonReproducing, e)
		return false
	}
	r.Reduced = e
	return true
}
