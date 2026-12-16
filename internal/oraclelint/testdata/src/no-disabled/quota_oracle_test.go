// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

const one = 1

var p = goracle.Property[int, goracle.Trace]{
	ID: "p", Law: goracle.Law{Statement: "one"}, Owns: []string{"quota.go#Do"},
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model:     func(int, goracle.Trace) goracle.Trace { return nil },
	Driver:    func(context.Context, int, goracle.Observe) error { return nil }, Check: goracle.Exact[int],
}

var once = goracle.Property[int, goracle.Trace]{
	ID: "once", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver, Check: p.Check,
	Histories: goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 2),
		Runs:      1,
	},
}

var onceConst = goracle.Property[int, goracle.Trace]{
	ID: "onceConst", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver, Check: p.Check,
	Histories: goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 2),
		Runs:      one,
	},
}

var enumerated = goracle.Property[int, goracle.Trace]{ID: "enumerated", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver, Check: p.Check, Histories: p.Histories}

func TestOK(t *testing.T) { goracle.Run(t, p) }

func TestSkipped(t *testing.T) {
	t.Skip("slow")
	goracle.Run(t, p)
}

func TestShort(t *testing.T) {
	if testing.Short() {
		return
	}
	goracle.Run(t, p)
}

func TestEnv(t *testing.T) {
	if os.Getenv("ENABLE") != "" {
		goracle.Run(t, p)
	}
}

func TestSwitch(t *testing.T) {
	switch os.Getenv("MODE") {
	case "full":
		goracle.Run(t, p)
	}
}

func TestSubtestReturn(t *testing.T) {
	t.Run("p", func(t *testing.T) {
		if os.Getenv("CI") == "" {
			return
		}
		goracle.Run(t, p)
	})
}

func TestHelperSkips(t *testing.T) {
	skipUnlessLong(t)
	goracle.Run(t, p)
}

func TestHelperGuards(t *testing.T) { runWhenEnabled(t) }

func TestHelperGuarded(t *testing.T) {
	if testing.Short() {
		registerAll(t)
	}
}

func TestAlias(t *testing.T) {
	run := goracle.Run
	run(t, p)
	skip := t.Skip
	_ = skip
}

func TestVariables(t *testing.T) {
	_ = os.Getenv("QUOTA_RUNS")
	_, _ = os.LookupEnv("GORACLE_RUNS")
	_ = os.Getenv("GORACLE_SEED")
	_ = os.Getenv("GORACLE_PATH")
	_ = os.Getenv("GORACLE_REPLAY")
	_ = os.Getenv(privateUnit)
	_ = os.Getenv("TESTDATA_PATH")
	goracle.Run(t, p)
}

const privateUnit = "QUOTA_UNIT"

func TestFatalIsNotAGuard(t *testing.T) {
	if err := os.Setenv("X", "1"); err != nil {
		t.Fatal(err)
	}
	goracle.Run(t, p)
}

// Run selects the replay itself, so this guard skips the history to replay.
func TestSkipsItsReplay(t *testing.T) {
	run, _ := goracle.Config{}.Read()
	if skip, _ := run.SkipsReplay(); skip {
		t.Skip()
	}
	goracle.Run(t, p)
}
