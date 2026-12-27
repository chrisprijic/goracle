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
//	gen.Commands(0, 10,
//		gen.StructOf[deposit](gen.Integer(1, 100)),
//		gen.StructOf[withdraw](gen.Integer(1, 100)))
//
// The type of start decides M. Write it out where a constant would give
// another one, as in Commands[int64](0, ...).
//
// A length is drawn as Slice draws it. For each step the parts take turns in
// random order, and a part has 20 draws to find a command that Check
// accepts. Weight makes a part more likely to go early. The sequence ends
// early when no part finds a command, as in a final state. A command that
// Check accepts one time in hundreds seldom appears, so keep the range of a
// part close to what Check accepts.
//
// Every shrink is legal too. It deletes spans of steps, largest first, or
// shrinks one step, and then drops each later step that Check no longer
// accepts. Two steps never shrink together: a fault that needs a balance of
// exactly 0 may end at a deposit and a withdrawal of 91.
//
// A failing history replays by seed and path. It prints no saved token,
// because another process cannot rebuild a Command from its data. When all
// steps are of one type, MapBack to a slice of that type gives it one.
//
// It takes back a legal sequence of at most max commands, each of which some
// part takes back, and nil as nil. To test how code refuses a step out of
// turn, draw the steps with Slice and OneOf instead.
//
// Go cannot check parts when it compiles, so Commands panics when one draws
// a type that is not a Command[M], or is nil or the zero Arbitrary. It also
// panics when there are no parts or max is negative.
func Commands[M any](start M, max int, parts ...source) Arbitrary[[]Command[M]] {
	const who = "gen.Commands"
	lengths(0, max, who)
	if len(parts) == 0 {
		panic(who + ": no parts")
	}
	kinds, shares := make([]Arbitrary[Command[M]], len(parts)), make([]int, len(parts))
	for i, p := range parts {
		if p == nil || !p.valid() {
			panic(who + ": part " + strconv.Itoa(i) + " is nil or the zero Arbitrary")
		}
		if want := reflect.TypeFor[Command[M]](); !assignable(want, p.drawn()) {
			panic(fmt.Sprintf("%s: part %d draws %v, which is not a %v", who, i, p.drawn(), want))
		}
		kinds[i], shares[i] = widen[Command[M]](p.open(who), who), p.share()
	}
	panicIfHuge(shares, who)
	return Arbitrary[[]Command[M]]{
		draw: func(r *rand.Rand, bias int) Tree[[]Command[M]] {
			n, each := length(r, bias, 0, max)
			cmds := make([]Tree[Command[M]], 0, n)
			state := start
			for len(cmds) < n {
				c, ok := allowed(r, each, kinds, shares, state)
				if !ok {
					break
				}
				cmds, state = append(cmds, c), c.value.Run(state)
			}
			return commandTree(start, cmds)
		},
		back: func(v []Command[M]) (Tree[[]Command[M]], error) {
			if len(v) > max {
				return Tree[[]Command[M]]{}, refuse(who, "length "+strconv.Itoa(len(v))+" is outside "+span(0, max))
			}
			if v == nil {
				return leaf[[]Command[M]](nil), nil
			}
			cmds := make([]Tree[Command[M]], len(v))
			state := start
			for i, c := range v {
				t, err := backThroughFirst(kinds, c, who, "part")
				if err == nil && !t.value.Check(state) {
					err = refuse(who, fmt.Sprintf("Check refuses %T after the commands before it", c))
				}
				if err != nil {
					return Tree[[]Command[M]]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				cmds[i], state = t, t.value.Run(state)
			}
			return commandTree(start, cmds), nil
		},
	}
}

// allowed draws a command that Check accepts in state, and reports whether
// it found one.
func allowed[M any](r *rand.Rand, bias int, kinds []Arbitrary[Command[M]], shares []int, state M) (Tree[Command[M]], bool) {
	for _, k := range turns(r, shares) {
		for range 20 {
			if c := kinds[k].draw(r, bias); c.value.Check(state) {
				return c, true
			}
		}
	}
	return Tree[Command[M]]{}, false
}

// commandTree is the tree of cmds, which are legal from start.
func commandTree[M any](start M, cmds []Tree[Command[M]]) Tree[[]Command[M]] {
	value, selves := gathered(cmds)
	// legal is the tree of cmds without each command that Check refuses. It
	// reuses the array of cmds.
	legal := func(cmds []Tree[Command[M]]) Tree[[]Command[M]] {
		state, kept := start, cmds[:0]
		for _, c := range cmds {
			if c.value.Check(state) {
				kept, state = append(kept, c), c.value.Run(state)
			}
		}
		clear(cmds[len(kept):]) // or the array would keep the dropped trees alive
		return commandTree(start, kept)
	}
	return Tree[[]Command[M]]{value: value, selves: selves, children: func(yield func(Tree[[]Command[M]]) bool) {
		for from, to := range spans(len(cmds), 0) {
			if !yield(legal(slices.Delete(slices.Clone(cmds), from, to))) {
				return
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
