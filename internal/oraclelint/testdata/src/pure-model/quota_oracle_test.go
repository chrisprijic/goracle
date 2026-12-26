// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"context"
	crand "crypto/rand"
	"math/rand/v2"
	"time"

	"fixture/clock"
	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

type trace = goracle.Trace

var law = goracle.Law{Statement: "one"}

func drive(_ context.Context, n int, observe goracle.Observe) error {
	observe("now", int(time.Now().Unix()))
	return nil
}

var clockModel = goracle.Property[int, trace]{
	ID: "clockModel", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive, Check: goracle.Exact[int],
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model: func(n int, _ trace) trace {
		return trace{{Checkpoint: "now", Value: int(time.Now().Unix())}}
	},
}

var helperModel = goracle.Property[int, trace]{
	ID: "helperModel", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model:     predict,
	Check: func(n int, got, want trace) *goracle.Violation {
		b := make([]byte, 1)
		_, _ = crand.Read(b)
		return nil
	},
}

var generated = goracle.Property[int, trace]{
	ID: "generated", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive, Check: goracle.Exact[int],
	Model: func(n int, _ trace) trace { return trace{{Checkpoint: "n", Value: clock.Fixed()}} },
	Histories: goracle.Generated[int]{
		Arbitrary: gen.Map(gen.Integer(0, 2), func(n int) int {
			return n + rand.IntN(3)
		}),
		Runs:   10,
		States: []goracle.State{{Name: "built"}},
		Constructed: []goracle.ConstructedHistory[int]{
			{Name: "built", Enters: []string{"built"}, Build: func(n int) int { return n + int(time.Since(start)) }},
			{Name: "plain", Enters: []string{"built"}, Build: func(n int) int { return n + 1 }},
		},
	},
	Calibrations: []goracle.Calibration[int]{
		{Name: "shift", History: goracle.Constructed("plain"), Law: "one", Fault: goracle.Corrupt(func(tr trace, _ int) (trace, bool) {
			return append(tr, goracle.Observation{Checkpoint: "x", Value: stamp()}), true
		})},
		{Name: "late", History: goracle.Constructed("plain"), Law: "one", Fault: goracle.Mutant(drive)},
	},
	Predict: func(int) map[string]bool { return map[string]bool{"built": rand.N(2) == 0} },
}

var seeded = goracle.Property[int, trace]{
	ID: "seeded", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive, Check: goracle.Exact[int],
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model: func(n int, _ trace) trace {
		rng := rand.New(rand.NewPCG(1, 2))
		var d time.Duration = time.Second
		return trace{{Checkpoint: "n", Value: rng.IntN(10) + int(d)}}
	},
}

var start = time.Unix(0, 0)

func stamp() int { return int(clock.Stamp()) }

var resolved = goracle.ResolvedProperty[int, string, trace]{
	ID: "resolved", Law: law, Owns: []string{"quota.go#Do"}, Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Resolve: func(n int) string {
		_ = time.Now()
		return ""
	},
}

// The generators in variables live in generators_test.go and in
// fixture/clock. A parameter and a variable without a value are opaque.
var sources = []goracle.Generated[int]{
	{Arbitrary: noisy, Runs: 10},
	{Arbitrary: gen.Map(gen.Slice(noisy, 0, 3), func(xs []int) int { return len(xs) }), Runs: 10},
	{Arbitrary: wobbly, Runs: 10},
	{Arbitrary: clock.Noisy, Runs: 10},
	{Arbitrary: steady, Runs: 10},
	{Arbitrary: opaque, Runs: 10},
	{Arbitrary: made, Runs: 10},
	{Arbitrary: factory(), Runs: 10},
	{Arbitrary: bound, Runs: 10},
	{Arbitrary: named, Runs: 10},
	{Arbitrary: fields.good, Runs: 10},
	{Arbitrary: wide9, Runs: 10},
	{Arbitrary: again(3), Runs: 10},
}

func sourced(a gen.Arbitrary[int]) []goracle.Generated[int] {
	jittered := gen.Map(gen.Integer(0, 9), func(n int) int { return n + int(time.Now().Unix()%2) })
	return []goracle.Generated[int]{{Arbitrary: jittered, Runs: 10}, {Arbitrary: a, Runs: 10}}
}
