package main

import (
	"fmt"
	"testing"
)

// --audit-reuse audits about its fraction of the stored mutants. It audited
// a 256th of that before.
func TestAuditFraction(t *testing.T) {
	n := 0
	for i := range 2000 {
		if audited(fmt.Sprint("key", i), 0.25) {
			n++
		}
	}
	if n < 400 || n > 600 {
		t.Fatalf("0.25 audited %d of 2000", n)
	}
	if !audited("key", 1) {
		t.Fatal("1 audits every stored mutant")
	}
}
