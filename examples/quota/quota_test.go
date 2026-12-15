// Spend accepts positive amounts up to the balance and leaves it unchanged
// on rejection. This oracle checks the remaining budget after every call.
//
//	q:=quota.Quota{Remaining:10}
//	q.Spend(0) // → false
//	q.Spend(10) // → true
//	q.Remaining // → 0
//
// The model totals accepted requests from one caller with ten units.
package quota_test

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/examples/quota"
	"github.com/chrisprijic/goracle/gen"
)

type result struct {
	Accepted bool
	Left     int
}

type history = []int

func predict(amounts history, _ goracle.Trace) goracle.Trace {
	var want goracle.Trace
	spent := 0
	for _, amount := range amounts {
		next := spent + amount
		ok := next > spent && next <= 10
		if ok {
			spent = next
		}
		want = append(want, goracle.Observation{Checkpoint: "spend", Value: result{ok, 10 - spent}})
		if spent == 10 {
			want = append(want, goracle.Observation{Checkpoint: "reach", Value: "empty"})
		}
	}
	return want
}

func drive(_ context.Context, amounts history, observe goracle.Observe) error {
	q := quota.Quota{Remaining: 10}
	for _, amount := range amounts {
		accepted := q.Spend(amount)
		observe("spend", result{accepted, q.Remaining})
		if q.Remaining == 0 {
			observe("reach", "empty")
		}
	}
	return nil
}

var spending = goracle.Property[history, goracle.Trace]{
	ID: "spending",
	Law: goracle.Law{
		Statement: "Each positive request within the balance spends its amount. All others leave the balance unchanged.",
		Authority: "Quota.Spend",
		Limits:    "One caller with ten units and up to 20 requests from -2 to 12.",
	},
	Owns: []string{"quota.go#Quota.Spend"},
	Histories: goracle.Generated[history]{
		Fixed: []goracle.FixedHistory[history]{
			{Name: "boundaries", History: history{0, -1, 11, 4, 6, 1}, Enters: []string{"empty"}},
		},
		Arbitrary:  gen.Slice(gen.Integer(-2, 12), 0, 20),
		FixedSeeds: []uint64{42}, Runs: 100,
		States: []goracle.State{{Name: "empty"}},
		Constructed: []goracle.ConstructedHistory[history]{
			{Name: "exhaust", Build: func(h history) history { return append(history{10}, h[min(len(h), 1):]...) }, Enters: []string{"empty"}},
		},
	},
	Model:  predict,
	Driver: drive,
	Check:  goracle.Exact[history],
	Calibrations: []goracle.Calibration[history]{
		{Name: "accept zero", History: goracle.Fixed("boundaries"), Law: "spend", Fault: goracle.Corrupt(func(trace goracle.Trace, _ history) (goracle.Trace, bool) {
			r := trace[0].Value.(result)
			r.Accepted = true
			trace[0].Value = r
			return trace, true
		})},
	},
}

func TestSpend(t *testing.T) { goracle.Run(t, spending) }

// FuzzSpend searches for a failing history with go test -fuzz=FuzzSpend.
// Plain go test judges each corpus entry.
func FuzzSpend(f *testing.F) { spending.Fuzz(f) }
