package gen

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
)

// Command is one step of a sequence that Commands draws. It acts on a model:
// M is what a test tracks to know which steps make sense, such as the money
// left in a budget.
//
// Run does not touch the code under test. A Driver does that, with a switch
// on the type of the command. Commands calls Check and Run many times before
// then, to draw, shrink and take back. So they must depend only on the
// command and state, and Run must return a new state and leave the old one
// as it was: a state that is a map or a slice needs a copy.
type Command[M any] interface {
	Check(state M) bool // whether the step may come now
	Run(state M) M      // the state after the step
}

// Commands draws sequences of at most max commands in which every step may
// follow the ones before it: Check accepts the state that they lead to from
// start. Each part draws one kind of command:
//
//	gen.Commands[gen.Command[int]](0, 10,
//		gen.StructOf[deposit](gen.Integer(1, 100)),
//		gen.StructOf[withdraw](gen.Integer(1, 100)))
//
// C is the type of a step: Command itself, an interface that asks for more
// methods, or the one type that every part draws.
//
// A length is drawn as Slice draws it. For each step the parts take turns in
// random order, and a part has 20 draws to find a command that Check
// accepts. The sequence ends early when no part finds one, as in a final
// state. A command that Check accepts one time in hundreds seldom appears,
// so keep the range of a part close to what Check accepts.
//
// Every shrink is legal too. It deletes spans of steps, largest first, or
// shrinks one step, and then drops each later step that Check no longer
// accepts. Two steps never shrink together: a fault that needs a balance of
// exactly 0 may end at a deposit and a withdrawal of 91.
//
// A failing history replays by seed and path. It also prints a saved token
// when its commands can be rebuilt from their data, as those of an interface
// type cannot.
//
// It takes back a legal sequence of at most max commands, each of which some
// part takes back, and nil as nil. To test how code refuses a step out of
// turn, draw the steps with Slice and OneOf instead.
//
// Go cannot check parts when it compiles, so Commands panics when one draws
// a type that is not a C, or is nil or the zero Arbitrary. It also panics
// when there are no parts or max is negative.
func Commands[C Command[M], M any](start M, max int, parts ...source) Arbitrary[[]C] {
	const who = "gen.Commands"
	lengths(0, max, who)
	if len(parts) == 0 {
		panic(who + ": no parts")
	}
	kinds := make([]Arbitrary[C], len(parts))
	for i, p := range parts {
		if p == nil || !p.valid() {
			panic(who + ": part " + strconv.Itoa(i) + " is nil or the zero Arbitrary")
		}
		if want := reflect.TypeFor[C](); !assignable(want, p.drawn()) {
			panic(fmt.Sprintf("%s: part %d draws %v, which is not a %v", who, i, p.drawn(), want))
		}
		kinds[i] = widen[C](p.open(who), who)
	}
	return Arbitrary[[]C]{
		draw: func(r *rand.Rand, bias int) Tree[[]C] {
			n, each := length(r, bias, 0, max)
			cmds := make([]Tree[C], 0, n)
			state := start
			for len(cmds) < n {
				c, ok := allowed(r, each, kinds, state)
				if !ok {
					break
				}
				cmds, state = append(cmds, c), c.value.Run(state)
			}
			return commandTree(start, cmds)
		},
		back: func(v []C) (Tree[[]C], error) {
			if len(v) > max {
				return Tree[[]C]{}, refuse(who, "length "+strconv.Itoa(len(v))+" is outside "+span(0, max))
			}
			if v == nil {
				return leaf[[]C](nil), nil
			}
			cmds := make([]Tree[C], len(v))
			state := start
			for i, c := range v {
				t, err := backThroughFirst(kinds, c, who, "part")
				if err == nil && !t.value.Check(state) {
					err = refuse(who, fmt.Sprintf("Check refuses %T after the commands before it", c))
				}
				if err != nil {
					return Tree[[]C]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				cmds[i], state = t, t.value.Run(state)
			}
			return commandTree(start, cmds), nil
		},
	}
}

// allowed draws a command that Check accepts in state, and reports whether
// it found one.
func allowed[C Command[M], M any](r *rand.Rand, bias int, kinds []Arbitrary[C], state M) (Tree[C], bool) {
	for _, k := range r.Perm(len(kinds)) {
		for range 20 {
			if c := kinds[k].draw(r, bias); c.value.Check(state) {
				return c, true
			}
		}
	}
	return Tree[C]{}, false
}

// commandTree is the tree of cmds, which are legal from start.
func commandTree[C Command[M], M any](start M, cmds []Tree[C]) Tree[[]C] {
	value, selves := gathered(cmds)
	// legal is the tree of cmds without each command that Check refuses. It
	// reuses the array of cmds.
	legal := func(cmds []Tree[C]) Tree[[]C] {
		state, kept := start, cmds[:0]
		for _, c := range cmds {
			if c.value.Check(state) {
				kept, state = append(kept, c), c.value.Run(state)
			}
		}
		clear(cmds[len(kept):]) // or the array would keep the dropped trees alive
		return commandTree(start, kept)
	}
	return Tree[[]C]{value: value, selves: selves, children: func(yield func(Tree[[]C]) bool) {
		n := len(cmds)
		for size := n; size > 0; size /= 2 {
			for at := 0; at+size <= n; at += size {
				if !yield(legal(slices.Delete(slices.Clone(cmds), at, at+size))) {
					return
				}
			}
		}
		state := start
		for i, cmd := range cmds {
			for c := range cmd.Shrinks() {
				if !c.value.Check(state) {
					continue
				}
				next := slices.Clone(cmds)
				next[i] = c
				if !yield(legal(next)) {
					return
				}
			}
			state = cmd.value.Run(state)
		}
	}}
}
