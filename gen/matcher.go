package gen

import "slices"

// matcher finds how a pattern matches a text. It looks at each step at most
// once for each place in the text, as Go's regexp does, so no pattern makes
// it take exponential time.
type matcher struct {
	steps []step
	start int
}

// step matches one rune of its class and goes to next[0]. Without a class it
// matches nothing and goes to any of next. The last step has no next.
type step struct {
	class *class
	next  []int
}

func newMatcher(p piece) *matcher {
	m := &matcher{steps: []step{{}}}
	m.start = p.link(m, 0)
	return m
}

func (m *matcher) add(s step) int {
	m.steps = append(m.steps, s)
	return len(m.steps) - 1
}

// way is a match of a text: its runes, and the turn taken at each step
// without a class. A piece takes its part from the front of both.
type way struct {
	text  []rune
	turns []int
}

func (w *way) turn() int {
	t := w.turns[0]
	w.turns = w.turns[1:]
	return t
}

// match returns a way to match the whole text, or nil. It tries the turns of
// a step in order.
func (m *matcher) match(text []rune) *way {
	// A state is a step and a place in the text, as one number.
	width := len(text) + 1
	type move struct{ from, to int }
	start := m.start * width
	before := make([]int, len(m.steps)*width) // the state before each, plus 1
	for todo := []move{{start, start}}; len(todo) > 0; {
		now := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if before[now.to] > 0 {
			continue
		}
		before[now.to] = now.from + 1
		s, at := m.steps[now.to/width], now.to%width
		switch {
		case s.class != nil:
			if at < len(text) && s.class.index(text[at]) >= 0 {
				todo = append(todo, move{now.to, s.next[0]*width + at + 1})
			}
		case s.next != nil:
			for _, next := range slices.Backward(s.next) {
				todo = append(todo, move{now.to, next*width + at})
			}
		case at == len(text):
			w := &way{text: text}
			for state := now.to; state != start; {
				last := before[state] - 1
				if s := m.steps[last/width]; s.class == nil {
					w.turns = append(w.turns, slices.Index(s.next, state/width))
				}
				state = last
			}
			slices.Reverse(w.turns)
			return w
		}
	}
	return nil
}
