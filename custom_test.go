package goracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// failing is a body that fails the comparison at checkpoint x under law.
func failing(law string) func() error {
	return func() error {
		return AtCheckpoint(law, "x", func() error { return errors.New("differs") })
	}
}

// Eight goroutines share one campaign while one of them changes every
// report it receives. The campaign keeps each failure once and its own
// report stays as it was.
func TestCampaignIsSafeForConcurrentUse(t *testing.T) {
	c := &Campaign{&campaign{u: &unitState{}}}
	c.Run("first", nil, failing("a"))
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 50 {
				err := c.Run(i, nil, failing([]string{"a", "b"}[i%2]))
				if r, ok := err.(*FailureReport); ok && g == 0 {
					r.Original.Trace = "changed"
					r.NonReproducing = append(r.NonReproducing, FailureEvidence{Fingerprint: "added"})
					if len(r.NonReproducing) > 1 {
						r.NonReproducing[0].Fingerprint = "changed"
					}
				}
			}
		})
	}
	wg.Wait()
	s := c.state
	r := s.report()
	b := fingerprint(primary(failing("b")()))
	if r.Original.Trace != `"first"` || s.attempts != 401 || len(r.NonReproducing) != 200 ||
		slices.ContainsFunc(r.NonReproducing, func(f FailureEvidence) bool { return f.Fingerprint != b }) {
		t.Errorf("after %d attempts: original %q, %d rejected reductions, want 401, \"first\" and 200 of %s", s.attempts, r.Original.Trace, len(r.NonReproducing), b)
	}
}

// A history whose wrapped join differs only in a later error reproduces
// the first failure, as its first error did.
func TestCampaignJudgesAWrappedJoinByItsFirstError(t *testing.T) {
	c := &Campaign{&campaign{u: &unitState{}}}
	for _, h := range []int{8, 4} {
		err := c.Run(h, nil, func() error {
			return fmt.Errorf("batch: %w", errors.Join(errors.New("read failed"), fmt.Errorf("cleanup of %d failed", h)))
		})
		if r, ok := errors.AsType[*FailureReport](err); !ok || r.Reduced.Trace != fmt.Sprint(h) {
			t.Errorf("history %d returned %v, want a report that reduces to it", h, err)
		}
	}
}

// unmarkedPrint is an unmarked failure's fingerprint. Upstream's holds
// JavaScript's typeof and the error's name, and Go's the error's type, so
// the comparison reads each as the same placeholder.
var unmarkedPrint = regexp.MustCompile(`\["unmarked",[^\]]*\]`)

// notReduced words upstream's report for a failure that no later attempt
// reproduced as the runner does. Upstream says a reduction reproduced it.
func notReduced(report string) string {
	lines := strings.Split(report, "\n")
	if len(lines) > 2 && strings.TrimPrefix(lines[1], "Original") == strings.TrimPrefix(lines[2], "Reduced") {
		lines[0] = "No oracle" + strings.TrimPrefix(lines[0], "Oracle")
		lines = slices.Delete(lines, 2, 3)
	}
	return strings.Join(lines, "\n")
}

// TestUpstreamFidelity runs each sequence of passes and failures that
// testdata/upstream ran through upstream's createOracleFailureFidelity
// through a Campaign, and compares what each call returned, the text of
// each report and the final report. An empty text stands for none.
func TestUpstreamFidelity(t *testing.T) {
	b, err := os.ReadFile("testdata/upstream/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Fidelity []struct {
			Steps, Outcomes, Reports []string
			Final                    string
		}
	}
	if err := json.Unmarshal(b, &file); err != nil || len(file.Fidelity) == 0 {
		t.Fatalf("no recorded fidelity: %v", err)
	}
	for _, want := range file.Fidelity {
		c := &Campaign{&campaign{u: &unitState{}}}
		var outcomes, reports []string
		for i, step := range want.Steps {
			err := c.Run(i+1, nil, func() error {
				if step == "" {
					return nil
				}
				var errs []error
				for part := range strings.SplitSeq(step, "+") {
					if text, ok := strings.CutPrefix(part, "!"); ok {
						errs = append(errs, errors.New(text))
					} else {
						errs = append(errs, failing(part)())
					}
				}
				if len(errs) == 1 {
					return errs[0]
				}
				return errors.Join(errs...)
			})
			outcome, report := "kept", ""
			if r, ok := err.(*FailureReport); ok {
				outcome, report = "report", r.Error()
			} else if step == "" {
				outcome = "pass"
			}
			outcomes, reports = append(outcomes, outcome), append(reports, unmarkedPrint.ReplaceAllString(report, "[unmarked]"))
		}
		final := ""
		if s := c.state; s.reduced != nil {
			final = unmarkedPrint.ReplaceAllString(s.report().Error(), "[unmarked]")
		}
		for i, r := range want.Reports {
			want.Reports[i] = notReduced(unmarkedPrint.ReplaceAllString(r, "[unmarked]"))
		}
		want.Final = notReduced(unmarkedPrint.ReplaceAllString(want.Final, "[unmarked]"))
		if !slices.Equal(outcomes, want.Outcomes) || !slices.Equal(reports, want.Reports) || final != want.Final {
			t.Errorf("%q: outcomes %q, reports %q, final %q\nupstream: %q, %q, %q", want.Steps, outcomes, reports, final, want.Outcomes, want.Reports, want.Final)
		}
	}
}
