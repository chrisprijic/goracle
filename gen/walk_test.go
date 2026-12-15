package gen_test

import (
	"math/rand/v2"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// stream is the runner's seeding convention: draw i of seed s has its own
// generator.
func stream(seed uint64, i int) *rand.Rand { return rand.New(rand.NewPCG(seed, uint64(i))) }

// failing returns the first draw, over seeds 0 and up, whose value fails.
func failing[T any](t *testing.T, a gen.Arbitrary[T], fails func(T) bool) (gen.Tree[T], uint64) {
	t.Helper()
	for seed := range uint64(10_000) {
		if tree := a.Draw(stream(seed, 0), 0); fails(tree.Value()) {
			return tree, seed
		}
	}
	t.Fatal("no draw failed")
	return gen.Tree[T]{}, 0
}

// shrink walks as the runner does: the first child that still fails
// becomes current, until no child fails. It returns the path it took.
func shrink[T any](tree gen.Tree[T], fails func(T) bool) (gen.Tree[T], []int) {
	var path []int
	for moved := true; moved; {
		moved = false
		i := 0
		for c := range tree.Shrinks() {
			if fails(c.Value()) {
				tree, path, moved = c, append(path, i), true
				break
			}
			i++
		}
	}
	return tree, path
}

// replay follows path from tree without judging, as a path replay does.
func replay[T any](tree gen.Tree[T], path []int) (gen.Tree[T], bool) {
	for _, want := range path {
		i, found := 0, false
		for c := range tree.Shrinks() {
			if i == want {
				tree, found = c, true
				break
			}
			i++
		}
		if !found {
			return gen.Tree[T]{}, false
		}
	}
	return tree, true
}

func children[T any](tree gen.Tree[T]) []T {
	var out []T
	for c := range tree.Shrinks() {
		out = append(out, c.Value())
	}
	return out
}

func mustBack[T any](t *testing.T, a gen.Arbitrary[T], v T) gen.Tree[T] {
	t.Helper()
	tree, err := a.TakeBack(v)
	if err != nil {
		t.Fatalf("take back %v: %v", v, err)
	}
	return tree
}

func panics(f func()) (msg any) {
	defer func() { msg = recover() }()
	f()
	return nil
}
