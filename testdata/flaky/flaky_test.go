package flaky

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func property(id string, model func(int, goracle.Trace) goracle.Trace, driver func(context.Context, int, goracle.Observe) error) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        id,
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "flaky fixture", Limits: "Zero and one."},
		Owns:      []string{"flaky.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0, 1}},
		Label:     func(n int) string { return strconv.Itoa(n) },
		Model:     model,
		Driver:    driver,
		Check:     goracle.Exact[int],
	}
}

// TestMain exits 1 after the tests of the first process pass, when
// FLAKY_FAIL is teardown, and panics after a failed test when it is panic.
func TestMain(m *testing.M) {
	code := m.Run()
	if os.Getenv("FLAKY_FAIL") == "panic" {
		panic("teardown")
	}
	if os.Getenv("FLAKY_FAIL") == "teardown" && os.Mkdir(os.Getenv("FLAKY_FIRST"), 0o700) == nil {
		code = 1
	}
	os.Exit(code)
}

// TestAllowed judges Allowed.
func TestAllowed(t *testing.T) {
	goracle.Run(t, property("allowed", func(n int, _ goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}}
	}, func(_ context.Context, n int, observe goracle.Observe) error {
		observe("allowed", Allowed(n))
		return nil
	}))
}

// TestFlaky observes the time its process started it, which differs from
// run to run, and with FLAKY_LINE set it observes Line instead. It
// calls Allowed once more for each shell level, which the store's
// fingerprint leaves out. FLAKY_FAIL makes it fail before its units, in
// them, outside them, or in them in the first process alone, which makes
// the directory FLAKY_FIRST.
func TestFlaky(t *testing.T) {
	at, line := time.Now().UnixNano(), 0
	if os.Getenv("FLAKY_LINE") != "" {
		at, line = 0, Line()
	}
	calls, _ := strconv.Atoi(os.Getenv("SHLVL"))
	fail := os.Getenv("FLAKY_FAIL")
	if fail == "first" && os.Mkdir(os.Getenv("FLAKY_FIRST"), 0o700) == nil {
		fail = "law"
	}
	if fail == "before" {
		t.Fatal("no fixture")
	}
	goracle.Run(t, property("flaky", func(_ int, trace goracle.Trace) goracle.Trace {
		if fail == "law" {
			return nil
		}
		return trace
	}, func(_ context.Context, n int, observe goracle.Observe) error {
		for range calls + 1 {
			Allowed(n)
		}
		observe("at", at)
		observe("line", line)
		return nil
	}))
	if fail == "outside" || fail == "panic" {
		t.Error("fails outside its units")
	}
}
