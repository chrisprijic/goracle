package site

import "testing"

// A reached arithmetic swap records an infection where it changes the value,
// as upstream's m(id) does (mutation-switch.cjs).
func TestArithmeticInfects(t *testing.T) {
	Begin(0)
	Arithmetic("changes", true, 1, 2)
	Arithmetic("same", true, 1, 0)
	n := 1
	Step("step", true, &n)
	s := End()
	if !s.Infected["changes"] || s.Infected["same"] || !s.Infected["step"] || !s.Hits["same"] {
		t.Fatalf("%+v", s)
	}
}
