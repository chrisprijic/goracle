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
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/examples/quota"
)

type result struct {
	Accepted bool
	Left     int
}

type history = []int

func predict(amounts history) goracle.Trace[result] {
	var want goracle.Trace[result]
	spent := 0
	for _, amount := range amounts {
		next := spent + amount
		ok := next > spent && next <= 10
		if ok {
			spent = next
		}
		want = append(want, goracle.Observation[result]{Checkpoint: "spend", Value: result{ok, 10 - spent}})
	}
	return want
}

func drive(amounts history, r *goracle.Recorder[result]) error {
	q := quota.Quota{Remaining: 10}
	for _, amount := range amounts {
		accepted := q.Spend(amount)
		r.Observe("spend", result{accepted, q.Remaining})
		if q.Remaining == 0 {
			r.Reach("empty")
		}
	}
	return nil
}

var spending = goracle.Property[history, result]{
	ID: "spending",
	Law: goracle.Law{
		Name:      "budget",
		Statement: "Each positive request within the balance spends its amount. All others leave the balance unchanged.",
		Authority: "Quota.Spend",
		Limits:    "One caller with ten units and requests from -2 to 12.",
	},
	Owns: []string{"quota.go#Quota.Spend"},
	Histories: goracle.GeneratedHistories[history]{
		Fixed: []goracle.FixedHistory[history]{
			{Name: "boundaries", History: history{0, -1, 11, 4, 6, 1}, Enters: []string{"empty"}},
		},
		Arbitrary: func(tape *goracle.Tape) history {
			requests := make(history, tape.Intn(21))
			for i := range requests {
				requests[i] = tape.Intn(15) - 2
			}
			return requests
		},
		FixedSeeds: []uint64{42}, Runs: 100,
		States: []string{"empty"},
		Constructed: []goracle.ConstructedHistory[history]{
			{Name: "exhaust", Build: func(h history) history { return append(history{10}, h...) }, Enters: []string{"empty"}},
		},
	},
	Model:  predict,
	Driver: drive,
	Calibrations: []goracle.Calibration[history, result]{
		{Name: "accept zero", History: "boundaries", Law: "budget", Corrupt: func(trace goracle.Trace[result]) goracle.Trace[result] {
			trace[0].Value.Accepted = true
			return trace
		}},
	},
}

func TestSpend(t *testing.T) { spending.Run(t) }
func FuzzSpend(f *testing.F) { spending.Fuzz(f) }
