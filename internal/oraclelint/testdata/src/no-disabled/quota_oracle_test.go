// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

const one = 1

var p = goracle.Property[int, int]{
	ID: "p", Law: goracle.Law{Name: "one"}, Owns: []string{"quota.go#Do"},
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model:     func(int) goracle.Trace[int] { return nil },
	Driver:    func(int, *goracle.Recorder[int]) error { return nil },
}

var once = goracle.Property[int, int]{
	ID: "once", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver,
	Histories: goracle.GeneratedHistories[int]{
		Arbitrary: func(t *goracle.Tape) int { return t.Intn(3) },
		Runs:      1,
	},
}

var onceConst = goracle.Property[int, int]{
	ID: "onceConst", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver,
	Histories: goracle.GeneratedHistories[int]{
		Arbitrary: func(t *goracle.Tape) int { return t.Intn(3) },
		Runs:      one,
	},
}

var enumerated = goracle.Property[int, int]{ID: "enumerated", Law: p.Law, Owns: p.Owns, Model: p.Model, Driver: p.Driver, Histories: p.Histories}

func TestOK(t *testing.T) { p.Run(t) }

func TestSkipped(t *testing.T) {
	t.Skip("slow")
	p.Run(t)
}

func TestShort(t *testing.T) {
	if testing.Short() {
		return
	}
	p.Run(t)
}

func TestEnv(t *testing.T) {
	if os.Getenv("ENABLE") != "" {
		p.Run(t)
	}
}

func TestSwitch(t *testing.T) {
	switch os.Getenv("MODE") {
	case "full":
		p.Run(t)
	}
}

func TestSubtestReturn(t *testing.T) {
	t.Run("p", func(t *testing.T) {
		if os.Getenv("CI") == "" {
			return
		}
		p.Run(t)
	})
}

func TestHelperSkips(t *testing.T) {
	skipUnlessLong(t)
	p.Run(t)
}

func TestHelperGuards(t *testing.T) { runWhenEnabled(t) }

func TestHelperGuarded(t *testing.T) {
	if testing.Short() {
		registerAll(t)
	}
}

func TestAlias(t *testing.T) {
	run := p.Run
	run(t)
	skip := t.Skip
	_ = skip
}

func TestVariables(t *testing.T) {
	_ = os.Getenv("MY_SEED")
	_, _ = os.LookupEnv("GORACLE_RUNS")
	_ = os.Getenv("GORACLE_SEED")
	_ = os.Getenv("GORACLE_PATH")
	_ = os.Getenv("GORACLE_REPLAY")
	_ = os.Getenv(privateUnit)
	_ = os.Getenv("HOME")
	p.Run(t)
}

const privateUnit = "QUOTA_UNIT"

func TestFatalIsNotAGuard(t *testing.T) {
	if err := os.Setenv("X", "1"); err != nil {
		t.Fatal(err)
	}
	p.Run(t)
}
