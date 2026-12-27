package gen_test

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// rising draws numbers in order, each at most 9 above the one before.
func rising(d *gen.Draws) []int {
	numbers := []int{gen.Draw(d, gen.Integer(0, 9))}
	for range gen.Draw(d, gen.Integer(0, 5)) {
		last := numbers[len(numbers)-1]
		numbers = append(numbers, gen.Draw(d, gen.Integer(last, last+9)))
	}
	return numbers
}

func isRising(numbers []int) bool {
	for i := 1; i < len(numbers); i++ {
		if step := numbers[i] - numbers[i-1]; step < 0 || step > 9 {
			return false
		}
	}
	return len(numbers) >= 1 && len(numbers) <= 6 && numbers[0] >= 0 && numbers[0] <= 9
}

func TestBuildShrinksOnlyToValuesThatItCanDraw(t *testing.T) {
	numbers := gen.Build(rising)
	for i := range 40 {
		level := []gen.Tree[[]int]{numbers.Draw(stream(1, i), i)}
		for range 3 {
			var next []gen.Tree[[]int]
			for _, tree := range level {
				if !isRising(tree.Value()) {
					t.Fatalf("draw %d reaches %v", i, tree.Value())
				}
				for c := range tree.Shrinks() {
					next = append(next, c)
				}
			}
			level = next[:min(len(next), 40)]
		}
	}
}

func TestBuildShrinksToTheSmallestFailure(t *testing.T) {
	word := gen.String(gen.PrintableASCII(), 0, 9)
	// Map has no inverse, so its parts cannot be taken back.
	doubled := gen.Map(gen.Integer(0, 50), func(n int) int { return 2 * n })
	for name, c := range map[string]struct {
		a     gen.Arbitrary[string]
		fails func(string) bool
		want  string
	}{
		"a later part depends on an earlier one": {
			gen.Build(func(d *gen.Draws) string { return fmt.Sprint(rising(d)) }),
			func(s string) bool { return s[1] >= '5' && len(strings.Fields(s)) >= 3 },
			"[5 5 5]",
		},
		"parts without an inverse": {
			gen.Build(func(d *gen.Draws) string { return fmt.Sprint(gen.Draw(d, doubled), gen.Draw(d, doubled)) }),
			func(s string) bool {
				var a, b int
				_, _ = fmt.Sscan(s, &a, &b)
				return a >= 10 && b > a
			},
			"10 12",
		},
		"a branch with parts of another type": {
			gen.Build(func(d *gen.Draws) string {
				if gen.Draw(d, gen.Bool()) {
					return "text " + gen.Draw(d, word)
				}
				return fmt.Sprint("number ", gen.Draw(d, gen.Integer(0, 99)))
			}),
			func(s string) bool { return len(s) >= len("number 1") },
			"number 0",
		},
	} {
		tree, seed := failing(t, c.a, c.fails)
		got, path := shrink(tree, c.fails)
		if got.Value() != c.want {
			t.Errorf("%s: seed %d shrinks to %s, want %s", name, seed, got.Value(), c.want)
		}
		if again, ok := replay(c.a.Draw(stream(seed, 0), 0), path); !ok || again.Value() != got.Value() {
			t.Errorf("%s: path %v replays another value", name, path)
		}
	}
}

func TestBuildKeepsTheOtherParts(t *testing.T) {
	digit := gen.Integer(0, 9)
	mapped := gen.Map(digit, func(n int) int { return -n }) // has no inverse
	three := gen.Build(func(d *gen.Draws) []int {
		return []int{gen.Draw(d, digit), gen.Draw(d, digit), gen.Draw(d, mapped)}
	})
	for i := range 40 {
		tree := three.Draw(stream(1, i), i)
		for c := range tree.Shrinks() {
			changed := 0
			for k := range 3 {
				if c.Value()[k] != tree.Value()[k] {
					changed++
				}
			}
			if changed != 1 {
				t.Fatalf("%v shrinks to %v, which changes %d parts", tree.Value(), c.Value(), changed)
			}
		}
	}
}

func TestBuildDrawsItsPartsAsTheyDrawAlone(t *testing.T) {
	number := gen.Integer(0, 1_000_000)
	pairs := gen.Build(func(d *gen.Draws) [2]int { return [2]int{gen.Draw(d, number), gen.Draw(d, number)} })
	edges, same := 0, 0
	for i := range 1000 {
		v := pairs.Draw(stream(1, i), i).Value()
		if v[0] < 20 || v[0] > 1_000_000-20 {
			edges++
		}
		if v[0] == v[1] {
			same++
		}
	}
	if edges < 100 || same > 100 {
		t.Errorf("of 1000 pairs, %d start at an edge and %d are equal", edges, same)
	}
}

func TestBuildInsideRecursiveShrinksToTheValueInside(t *testing.T) {
	trees := gen.Recursive(gen.Constant[any]("x"), func(self gen.Arbitrary[any]) gen.Arbitrary[[]any] {
		return gen.Build(func(d *gen.Draws) []any {
			var in []any
			for range gen.Draw(d, gen.Integer(1, 3)) {
				in = append(in, gen.Draw(d, self))
			}
			return in
		})
	}, 4)
	fails := func(v any) bool { in, ok := v.([]any); return ok && len(in) == 2 }
	tree, seed := failing(t, trees, func(v any) bool {
		in, ok := v.([]any)
		return ok && len(in) == 1 && fails(in[0])
	})
	first, _ := first(tree, fails)
	if got, _ := shrink(first, fails); fmt.Sprint(got.Value()) != "[x x]" {
		t.Errorf("seed %d shrinks to %v, want [x x]", seed, got.Value())
	}
}

// first returns the first child of tree that fails.
func first[T any](tree gen.Tree[T], fails func(T) bool) (gen.Tree[T], bool) {
	for c := range tree.Shrinks() {
		if fails(c.Value()) {
			return c, true
		}
	}
	return tree, false
}

// A loop that ends on true gets longer when that true shrinks to false.
func TestBuildStopsShrinkingALoopThatGrows(t *testing.T) {
	stop := gen.Custom(func(*rand.Rand) bool { return true }, func(v bool) iter.Seq[bool] {
		return func(yield func(bool) bool) {
			if v {
				yield(false)
			}
		}
	}, func(bool) bool { return true })
	for name, stop := range map[string]gen.Arbitrary[bool]{"always true at first": stop, "either": gen.Bool()} {
		loops := gen.Build(func(d *gen.Draws) int {
			n := 0
			for !gen.Draw(d, stop) {
				n++
			}
			return n
		})
		for i := range 100 {
			tree, steps := loops.Draw(stream(1, i), i), 0
			parts := tree.Value() + 1
			for next, ok := first(tree, func(int) bool { return true }); ok; next, ok = first(next, func(int) bool { return true }) {
				if steps++; steps > parts {
					t.Fatalf("%s: draw %d, a loop of %d, still shrinks after %d steps", name, i, parts, steps)
				}
			}
		}
	}
}

func TestBuildTakesNothingBack(t *testing.T) {
	if _, err := gen.Build(rising).TakeBack([]int{1}); err == nil || err.Error() != "gen.Build: a function that draws has no inverse" {
		t.Errorf("got error %v", err)
	}
}

func TestBuildPanicsOnABadCall(t *testing.T) {
	draw := func(body func(*gen.Draws) int) func() {
		return func() { gen.Build(body).Draw(stream(1, 0), 0) }
	}
	var late *gen.Draws
	for want, call := range map[string]func(){
		"gen.Build: nil body":               draw(nil),
		"gen.Draw: a is the zero Arbitrary": draw(func(d *gen.Draws) int { return gen.Draw(d, gen.Arbitrary[int]{}) }),
		"gen.Draw: the body of its gen.Build has returned": func() {
			draw(func(d *gen.Draws) int { late = d; return 0 })()
			gen.Draw(late, gen.Bool())
		},
	} {
		if got := panics(call); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
	if !slices.Equal(gen.SampleSeed(gen.Build(func(*gen.Draws) int { return 7 }), 1, 2), []int{7, 7}) {
		t.Error("a body that draws nothing does not give its value")
	}
}
