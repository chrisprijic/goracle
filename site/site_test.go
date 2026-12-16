package site

import (
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/meter"
)

// unit runs f in one unit's window and returns what the window recorded.
func unit(f func()) meter.Stats {
	meter.Begin(0, nil)
	defer meter.Release()
	f()
	return meter.End()
}

// A reached arithmetic swap records an infection where it changes the value,
// as upstream's m(id) does (mutation-switch.cjs).
func TestArithmeticInfects(t *testing.T) {
	s := unit(func() {
		Arithmetic("changes", true, 1, 2)
		Arithmetic("same", true, 1, 0)
		n := 1
		Step("step", true, &n)
	})
	if !s.Infected["changes"] || s.Infected["same"] || !s.Infected["step"] || !s.Hits["same"] {
		t.Fatalf("%+v", s)
	}
}

// A unit keeps the first operands each comparison saw, as upstream keeps
// each test's first pair (capture-setup.mjs line 809).
func TestFirstOperands(t *testing.T) {
	s := unit(func() {
		Order("o", "<", 1, 2)
		Order("o", "<", 3, 3)
	})
	if len(s.Operands["o"]) != 1 || s.Operands["o"][0] != "1, 2" || !s.Infected["o"] {
		t.Fatalf("%+v", s)
	}
}

// A long string shows as its first 37 characters and a digest of the
// whole, so strings that differ past the cut still differ, and the cut
// keeps whole characters.
func TestLongStringOperands(t *testing.T) {
	long := strings.Repeat("é", 45)
	a, b := scalar(long+"a"), scalar(long+"b")
	if a == b || !strings.HasPrefix(a, `"`+strings.Repeat("é", 37)+`..."#`) || len(a) != len(b) {
		t.Fatalf("%s and %s", a, b)
	}
	if s := scalar(strings.Repeat("é", 40)); s != `"`+strings.Repeat("é", 40)+`"` {
		t.Fatalf("a string of 40 characters is cut: %s", s)
	}
}
