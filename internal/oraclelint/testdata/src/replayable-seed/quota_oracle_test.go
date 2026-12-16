// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/route"
)

const pinned = 7

var fixed = []uint64{1, 2, pinned}

var clocked = goracle.Property[int, goracle.Trace]{
	ID: "clocked", Law: law, Owns: []string{"quota.go#Do"}, Model: model, Driver: drive, Check: goracle.Exact[int],
	Histories: goracle.Generated[int]{
		Arbitrary: generate, Runs: 10,
		FixedSeeds: []uint64{42, uint64(time.Now().UnixNano())},
	},
}

var helped = goracle.Property[int, goracle.Trace]{
	ID: "helped", Law: law, Owns: []string{"quota.go#Do"}, Model: model, Driver: drive, Check: goracle.Exact[int],
	Histories: goracle.Generated[int]{
		Arbitrary: generate, Runs: 10,
		FixedSeeds: seeds(),
	},
}

var pinnedSeeds = goracle.Property[int, goracle.Trace]{
	ID: "pinned", Law: law, Owns: []string{"quota.go#Do"}, Model: model, Driver: drive, Check: goracle.Exact[int],
	Histories: goracle.Generated[int]{
		Arbitrary: generate, Runs: 10,
		FixedSeeds: append(fixed, 9),
	},
}

var (
	drawn  = route.Parameters{}.DeclareFixedSeed(rand.Uint64())
	steady = route.Parameters{}.DeclareFixedSeed(pinned)
)

func TestSharedEnvironment(t *testing.T) {
	t.Setenv("GORACLE_SEED", "1")
	os.Setenv("GORACLE_RUNS_MULTIPLIER", "1")
	os.Unsetenv("GORACLE_REPLAY")
	t.Setenv("OTHER", "1")
	goracle.Run(t, helped)
}
