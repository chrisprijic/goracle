// This oracle owns quota.go#Quota.Spend: a spend within the balance
// succeeds and lowers it, and any other spend leaves it unchanged.
//
//	q := quota.New(10)
//	q.Spend(ctx, 0)  // → false
//	q.Spend(ctx, 10) // → true
//	q.Remaining      // → 0
//
// The law: after every request the balance is ten minus the accepted
// requests. Limits: one caller.
package quota_test

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

type history = []int

type result struct {
	Accepted bool
	Left     int
}

var boundaries = history{0, 10}

var spending = goracle.Property[history, result]{
	ID:   "spending",
	Law:  goracle.Law{Name: "budget", Statement: "The balance is ten minus the accepted requests."},
	Owns: []string{"quota.go#Quota.Spend", "quota.go#New", "quota.go"},
	Histories: goracle.GeneratedHistories[history]{
		Fixed: []goracle.FixedHistory[history]{
			{Name: "boundaries", History: boundaries, Enters: []string{"empty"}},
		},
		Arbitrary: func(tape *goracle.Tape) history {
			h := make(history, tape.Intn(8))
			for i := range h {
				h[i] = tape.Intn(14) - 2
			}
			return h
		},
		Runs:       100,
		FixedSeeds: seeds,
		States:     []string{"empty"},
		Constructed: []goracle.ConstructedHistory[history]{
			{Name: "exhaust", Enters: []string{"empty"}, Build: func(h history) history { return append(history{10}, h...) }},
		},
	},
	Model:  predict,
	Driver: drive,
	Calibrations: []goracle.Calibration[history, result]{
		{Name: "accept zero", History: "boundaries", Law: "budget", Corrupt: func(tr goracle.Trace[result]) goracle.Trace[result] {
			tr[0].Value.Accepted = true
			return tr
		}},
	},
}

const firstSeed = 1

var seeds = []uint64{firstSeed, 42}

func TestSpend(t *testing.T) { spending.Run(t) }

func TestRegistered(t *testing.T) {
	t.Parallel()
	registerAll(t)
}

func TestSubtest(t *testing.T) {
	t.Run("spending", func(t *testing.T) { spending.Run(t) })
}

func TestLocal(t *testing.T) {
	local := goracle.Property[history, result]{ID: "local", Law: spending.Law, Owns: []string{"quota.go"}, Histories: goracle.EnumeratedHistories[history]{Enumerated: []history{boundaries}}, Model: predict, Driver: drive}
	local.Run(t)
}

func FuzzSpend(f *testing.F) { spending.Fuzz(f) }

var resolved = goracle.Property[history, result]{
	ID: "resolved", Law: spending.Law, Owns: spending.Owns, Histories: goracle.EnumeratedHistories[history]{Enumerated: []history{boundaries}},
	Resolve: func(h history) goracle.Plan[result] {
		return goracle.Plan[result]{Driver: func(r *goracle.Recorder[result]) error { return drive(h, r) }, Model: func(goracle.Trace[result]) goracle.Trace[result] { return predict(h) }}
	},
}
var traced = goracle.Property[history, result]{
	ID: "traced", Law: spending.Law, Owns: spending.Owns, Histories: goracle.EnumeratedHistories[history]{Enumerated: []history{boundaries}},
	Driver: drive, ModelWithTrace: func(h history, _ goracle.Trace[result]) goracle.Trace[result] { return predict(h) },
}

func TestTraced(t *testing.T)   { traced.Run(t) }
func TestResolved(t *testing.T) { resolved.Run(t) }
