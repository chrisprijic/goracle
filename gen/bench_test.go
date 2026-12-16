package gen_test

import (
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var ints = gen.Slice(gen.Integer(0, 1000), 0, 100)

func BenchmarkSliceDraw(b *testing.B) {
	for i := 0; b.Loop(); i++ {
		ints.Draw(stream(1, i), i)
	}
}

// BenchmarkSliceShrink walks one failing draw of about 50 elements down to
// the one element that fails.
func BenchmarkSliceShrink(b *testing.B) {
	fails := func(v []int) bool { return slices.ContainsFunc(v, func(x int) bool { return x >= 900 }) }
	var tree gen.Tree[[]int]
	for i := 0; ; i++ {
		if tree = ints.Draw(stream(1, i), i); fails(tree.Value()) && len(tree.Value()) >= 50 {
			break
		}
	}
	for b.Loop() {
		if got, _ := shrink(tree, fails); !slices.Equal(got.Value(), []int{900}) {
			b.Fatalf("shrank to %v", got.Value())
		}
	}
}
