package listed

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

// LISTED_FIXTURE picks the property. The default lists Check and sees zero
// rejected. "weak" sees only one, "listed" is weak and lists helper too, and
// "broken" fails with no mutant active.
func TestCheck(t *testing.T) {
	owns, cases := []string{"listed.go#Check"}, []int{0, 1}
	driver := func(_ context.Context, n int, observe goracle.Observe) error {
		observe("positive", Check(n))
		return nil
	}
	switch os.Getenv("LISTED_FIXTURE") {
	case "weak":
		cases = []int{1}
	case "listed":
		cases = []int{1}
		owns = append(owns, "listed.go#helper")
	case "broken":
		driver = func(_ context.Context, n int, observe goracle.Observe) error {
			observe("positive", Check(n))
			return errors.New("broken baseline")
		}
	}
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "check",
		Law:       goracle.Law{Statement: "Only a positive number passes.", Authority: "listed fixture", Limits: "Zero and one."},
		Owns:      owns,
		Histories: goracle.Enumerated[int]{Cases: cases},
		Label:     func(n int) string { return fmt.Sprint(n) },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "positive", Value: n > 0}} },
		Driver:    driver,
		Check:     goracle.Exact[int],
	})
}
