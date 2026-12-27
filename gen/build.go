package gen

import (
	"iter"
	"math"
	"math/rand/v2"
	"slices"
)

// Build draws what body returns. The body draws its parts one at a time with
// Draw, so a part can depend on the ones before it, in a loop or a branch:
//
//	gen.Build(func(d *gen.Draws) []int {
//		rising := []int{gen.Draw(d, gen.Integer(0, 9))}
//		for range gen.Draw(d, gen.Integer(0, 5)) {
//			last := rising[len(rising)-1]
//			rising = append(rising, gen.Draw(d, gen.Integer(last, last+9)))
//		}
//		return rising
//	})
//
// Every shrink runs body again with one part made smaller. The parts before
// that one stay. A later part stays when its new arbitrary takes it back, and
// is drawn again otherwise. A part that the smaller value adds does not shrink
// itself. So body must draw the same parts whenever it is
// run with the same values, and must not change a value that it drew.
//
// A loop gets shorter only at its end, as here, where a Slice can lose any of
// its elements. Build cannot take a value back either. So prefer Slice,
// StructOf or MapBack where they can make the value. Build panics when body is
// nil.
func Build[T any](body func(d *Draws) T) Arbitrary[T] {
	if body == nil {
		panic("gen.Build: nil body")
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] {
			return buildTree(body, Draws{seed: r.Uint64(), bias: bias, most: math.MaxInt})
		},
		back: func(T) (Tree[T], error) {
			return Tree[T]{}, refuse("gen.Build", "a function that draws has no inverse")
		},
	}
}

// Draws is what the body of a Build draws from, until it returns.
type Draws struct {
	seed uint64 // part i draws from stream i of it
	bias int
	// parts are the trees drawn so far, and before those that the last run
	// drew. Of these, the first same belong to the arbitraries that this run
	// draws from too.
	parts, before []drawnPart
	same          int
	// most is how many parts can shrink: as many as the first run drew. If a
	// part that a shrink added could shrink too, one like it could follow each
	// time without end.
	most int
	over bool
}

// drawnPart is a Tree of any type.
type drawnPart interface {
	smaller() iter.Seq[drawnPart]
	inside() iter.Seq[self]
}

func (t Tree[T]) smaller() iter.Seq[drawnPart] {
	return func(yield func(drawnPart) bool) {
		for c := range t.Shrinks() {
			if !yield(c) {
				return
			}
		}
	}
}

func (t Tree[T]) inside() iter.Seq[self] { return t.selves }

// Draw draws the next part of a Build from a. It panics when the body of the
// Build has returned, and when a is the zero Arbitrary or has a weight.
func Draw[T any](d *Draws, a Arbitrary[T]) T {
	panicIfUnfit(a, "gen.Draw: a")
	if d.over {
		panic("gen.Draw: the body of its gen.Build has returned")
	}
	at := len(d.parts)
	var t Tree[T]
	kept := false
	if at < len(d.before) {
		t, kept = d.before[at].(Tree[T])
	}
	if kept && at >= d.same {
		var err error
		t, err = a.back(t.value)
		kept = err == nil
	}
	if !kept {
		t = a.draw(rand.New(rand.NewPCG(d.seed, uint64(at))), d.bias)
	}
	if at >= d.most {
		t = leaf(t.value)
	}
	d.parts = append(d.parts, t)
	return t.value
}

// buildTree runs body with d, and again for each smaller part.
func buildTree[T any](body func(*Draws) T, d Draws) Tree[T] {
	run := d
	value := body(&run)
	run.over = true
	if d.most == math.MaxInt {
		d.most = len(run.parts)
	}
	var in []iter.Seq[self]
	for _, p := range run.parts {
		if s := p.inside(); s != nil {
			in = append(in, s)
		}
	}
	return Tree[T]{value: value, selves: joined(in...), children: func(yield func(Tree[T]) bool) {
		for i, p := range run.parts {
			for c := range p.smaller() {
				next := slices.Clone(run.parts)
				next[i] = c
				if !yield(buildTree(body, Draws{seed: d.seed, bias: d.bias, before: next, same: i + 1, most: d.most})) {
					return
				}
			}
		}
	}}
}
