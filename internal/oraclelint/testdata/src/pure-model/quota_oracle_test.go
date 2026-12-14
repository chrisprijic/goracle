// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	crand "crypto/rand"
	"math/rand/v2"
	"time"

	"fixture/clock"
	"github.com/chrisprijic/goracle"
)

type trace = goracle.Trace[int]

var law = goracle.Law{Name: "one"}

func drive(n int, r *goracle.Recorder[int]) error {
	r.Observe("now", int(time.Now().Unix()))
	return nil
}

var clockModel = goracle.Property[int, int]{
	ID: "clockModel", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model: func(n int) trace {
		return trace{{Checkpoint: "now", Value: int(time.Now().Unix())}}
	},
}

var helperModel = goracle.Property[int, int]{
	ID: "helperModel", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model:     predict,
	Check: func(n int, got, want trace) *goracle.Violation {
		b := make([]byte, 1)
		_, _ = crand.Read(b)
		return nil
	},
}

var generated = goracle.Property[int, int]{
	ID: "generated", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Model: func(n int) trace { return trace{{Checkpoint: "n", Value: clock.Fixed()}} },
	Histories: goracle.GeneratedHistories[int]{
		Arbitrary: func(t *goracle.Tape) int {
			return t.Intn(3) + rand.IntN(3)
		},
		Runs:   10,
		States: []string{"built"},
		Constructed: []goracle.ConstructedHistory[int]{
			{Name: "built", Enters: []string{"built"}, Build: func(n int) int { return n + int(time.Since(start)) }},
			{Name: "plain", Enters: []string{"built"}, Build: func(n int) int { return n + 1 }},
		},
	},
	Calibrations: []goracle.Calibration[int, int]{
		{Name: "shift", History: "plain", Law: "one", Corrupt: func(tr trace) trace { return append(tr, goracle.Observation[int]{Checkpoint: "x", Value: stamp()}) }},
	},
	Predict: func(int) map[string]bool { return map[string]bool{"built": rand.N(2) == 0} },
}

var seeded = goracle.Property[int, int]{
	ID: "seeded", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model: func(n int) trace {
		rng := rand.New(rand.NewPCG(1, 2))
		var d time.Duration = time.Second
		return trace{{Checkpoint: "n", Value: rng.IntN(10) + int(d)}}
	},
}

var start = time.Unix(0, 0)

func stamp() int { return int(clock.Stamp()) }

var impureRelation = goracle.Property[int, int]{
	ID: "order", Law: law, Owns: []string{"quota.go#Do"}, Driver: drive,
	Relation: func(n int, a, b goracle.Observation[int]) *goracle.Violation {
		_ = time.Now()
		return nil
	},
}
