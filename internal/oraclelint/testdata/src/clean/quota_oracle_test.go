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
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

type history = []int

type result struct {
	Accepted bool
	Left     int
}

var boundaries = history{0, 10}

var spending = goracle.Property[history, goracle.Trace]{
	ID:   "spending",
	Law:  goracle.Law{Statement: "The balance is ten minus the accepted requests.", Authority: "Quota.Spend", Limits: "One caller."},
	Owns: []string{"quota.go#Quota.Spend", "quota.go#New", "quota.go"},
	Histories: goracle.Generated[history]{
		Fixed: []goracle.FixedHistory[history]{
			{Name: "boundaries", History: boundaries, Enters: []string{"empty"}},
		},
		Arbitrary:  gen.Slice(gen.Integer(-2, 12), 0, 8),
		Runs:       100,
		FixedSeeds: seeds,
		States:     []goracle.State{{Name: "empty"}},
		Constructed: []goracle.ConstructedHistory[history]{
			{Name: "exhaust", Enters: []string{"empty"}, Build: func(h history) history { return append(history{10}, h...) }},
		},
	},
	Model:  predict,
	Driver: drive,
	Check:  goracle.Exact[history],
	Calibrations: []goracle.Calibration[history]{
		{Name: "accept zero", History: goracle.Fixed("boundaries"), Law: "spend", Fault: goracle.Corrupt(func(tr goracle.Trace, _ history) (goracle.Trace, bool) {
			tr[0].Value = result{true, 10}
			return tr, true
		})},
	},
}

const firstSeed = 1

var seeds = []uint64{firstSeed, 42}

func TestSpend(t *testing.T) { goracle.Run(t, spending) }

func TestRegistered(t *testing.T) {
	t.Parallel()
	registerAll(t)
}

func TestSubtest(t *testing.T) {
	t.Run("spending", func(t *testing.T) { goracle.Run(t, spending) })
}

func TestLocal(t *testing.T) {
	local := goracle.Property[history, goracle.Trace]{ID: "local", Law: spending.Law, Owns: []string{"quota.go"}, Histories: goracle.Enumerated[history]{Cases: []history{boundaries}}, Model: predict, Driver: drive, Check: goracle.Exact[history]}
	goracle.Run(t, local)
}

func FuzzSpend(f *testing.F) { spending.Fuzz(f) }

var resolved = goracle.ResolvedProperty[history, history, goracle.Trace]{
	ID: "resolved", Law: spending.Law, Owns: spending.Owns, Histories: goracle.Enumerated[history]{Cases: []history{boundaries}},
	Resolve: slices.Clone[history], Model: predict, Driver: drive, Check: goracle.Exact[history],
}

func TestResolved(t *testing.T) { goracle.Run(t, resolved, &spending) }

func TestConfigured(t *testing.T) { goracle.Config{EnvPrefix: "QUOTA"}.Run(t, resolved) }
