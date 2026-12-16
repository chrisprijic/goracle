package site

import (
	"testing"

	"github.com/chrisprijic/goracle/internal/meter"
)

// open runs the benchmark inside one unit's window, as a unit's driver
// calls instrumented code.
func open(b *testing.B) {
	meter.Begin(0, nil)
	b.Cleanup(meter.Release)
}

func BenchmarkTick(b *testing.B) {
	open(b)
	for b.Loop() {
		Tick(false)
	}
}

func BenchmarkArithmetic(b *testing.B) {
	open(b)
	n := 0
	for b.Loop() {
		n = Arithmetic("arithmetic", true, n, 1)
	}
}

func BenchmarkOrder(b *testing.B) {
	open(b)
	n := 0
	for b.Loop() {
		if Order("order", "<", n, 5) {
			n++
		} else {
			n = 0
		}
	}
}

// BenchmarkParallel runs a mix of sites on GOMAXPROCS goroutines, which
// share the window's lock.
func BenchmarkParallel(b *testing.B) {
	open(b)
	b.RunParallel(func(pb *testing.PB) {
		n := 0
		for pb.Next() {
			Tick(false)
			n = Arithmetic("arithmetic", true, n, 1)
			if Branch("yes", "no", Order("order", "<", n, 5)) {
				n = 0
			}
		}
	})
}
