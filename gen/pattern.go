package gen

import (
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// piece is a compiled part of a regular expression.
type piece interface {
	// least is the fewest runes a match has.
	least() int
	// draw draws a match of at most room runes. room is at least least.
	draw(r *rand.Rand, bias, room int) Tree[string]
	// ends returns where the matches that start at from end, with repeats.
	ends(t *reader, from int) []int
	// tree is the tree of the match text[from:to].
	tree(t *reader, from, to int) Tree[string]
}

// reader finds how a pattern matches a text. It remembers what it found, so
// the work grows with a power of the length of the text, never
// exponentially.
type reader struct {
	text []rune
	seen map[visit][]int
}

type visit struct {
	p    piece
	from int
}

// read returns the tree of the whole text, and whether p matches it.
func (t *reader) read(p piece) (Tree[string], bool) {
	if !slices.Contains(t.ends(p, 0), len(t.text)) {
		return Tree[string]{}, false
	}
	return p.tree(t, 0, len(t.text)), true
}

func (t *reader) ends(p piece, from int) []int {
	v := visit{p, from}
	to, ok := t.seen[v]
	if !ok {
		to = p.ends(t, from)
		t.seen[v] = to
	}
	return to
}

// class matches one rune of its ranges, which are pairs of bounds.
type class struct {
	ranges []rune
	size   int // how many runes the ranges hold
	drawn  int // how many of them, from the first, a draw picks from
}

// newClass leaves out surrogates, which no string holds. When the ranges
// reach the end of Unicode, printable ASCII comes first, and only it is
// drawn.
func newClass(ranges []rune) *class {
	c := &class{}
	add := func(lo, hi rune) {
		for i := 0; i < len(ranges); i += 2 {
			if a, b := max(lo, ranges[i]), min(hi, ranges[i+1]); a <= b {
				c.ranges = append(c.ranges, a, b)
				c.size += int(b-a) + 1
			}
		}
	}
	if n := len(ranges); n > 0 && ranges[n-1] == unicode.MaxRune {
		add(' ', '~')
		c.drawn = c.size
		add(0, ' '-1)
		add('~'+1, 0xD7FF)
	} else {
		add(0, 0xD7FF)
	}
	add(0xE000, unicode.MaxRune)
	if c.drawn == 0 {
		c.drawn = c.size
	}
	return c
}

func (c *class) least() int { return 1 }

func (c *class) draw(r *rand.Rand, _, _ int) Tree[string] { return c.at(r.IntN(c.drawn)) }

// at is the tree of the rune at an index of the ranges, which shrinks as an
// integer does.
func (c *class) at(index int) Tree[string] {
	t, _ := Integer(0, c.size-1).back(index)
	return mapTree(t, func(k int) string {
		i := 0
		for ; k > int(c.ranges[i+1]-c.ranges[i]); i += 2 {
			k -= int(c.ranges[i+1]-c.ranges[i]) + 1
		}
		return string(c.ranges[i] + rune(k))
	})
}

// index returns the place of x in the ranges, or -1.
func (c *class) index(x rune) int {
	before := 0
	for i := 0; i < len(c.ranges); i += 2 {
		if c.ranges[i] <= x && x <= c.ranges[i+1] {
			return before + int(x-c.ranges[i])
		}
		before += int(c.ranges[i+1]-c.ranges[i]) + 1
	}
	return -1
}

func (c *class) ends(t *reader, from int) []int {
	if from == len(t.text) || c.index(t.text[from]) < 0 {
		return nil
	}
	return []int{from + 1}
}

func (c *class) tree(t *reader, from, _ int) Tree[string] { return c.at(c.index(t.text[from])) }

// either matches what one of its branches matches.
type either struct{ branches []piece }

func (c *either) least() int {
	least := c.branches[0].least()
	for _, b := range c.branches {
		least = min(least, b.least())
	}
	return least
}

func (c *either) draw(r *rand.Rand, bias, room int) Tree[string] {
	var fit []piece
	for _, b := range c.branches {
		if b.least() <= room {
			fit = append(fit, b)
		}
	}
	return fit[r.IntN(len(fit))].draw(r, bias, room)
}

func (c *either) ends(t *reader, from int) []int {
	var all []int
	for _, b := range c.branches {
		all = append(all, t.ends(b, from)...)
	}
	return all
}

func (c *either) tree(t *reader, from, to int) Tree[string] {
	i := slices.IndexFunc(c.branches, func(b piece) bool { return slices.Contains(t.ends(b, from), to) })
	return c.branches[i].tree(t, from, to)
}

// series matches its pieces one after another. A repeat has one piece, which
// it matches from low to high times, or without a limit when high is -1. Any
// other series matches each of its pieces once.
type series struct {
	pieces    []piece
	low, high int
	fewest    int
}

func newSeries(pieces []piece, low, high int) *series {
	s := &series{pieces: pieces, low: low, high: high}
	for i := range low {
		s.fewest += s.piece(i).least()
	}
	return s
}

func (s *series) piece(i int) piece { return s.pieces[min(i, len(s.pieces)-1)] }

func (s *series) least() int { return s.fewest }

func (s *series) draw(r *rand.Rand, bias, room int) Tree[string] {
	n, each, spare := s.low, bias, room-s.fewest
	if s.low != s.high {
		more := spare
		if least := s.pieces[0].least(); least > 0 {
			more /= least
		}
		if s.high >= 0 {
			more = min(more, s.high-s.low)
		}
		n, each = length(r, bias, s.low, s.low+more)
		spare -= (n - s.low) * s.pieces[0].least()
	}
	parts := make([]Tree[string], n)
	// In random order, so that no place gets most of the room every time. An
	// empty repeat that is not needed ends the draw: it takes no room, so
	// nested repeats could go on for ages.
	order := r.Perm(n)
	for k, i := range order {
		least := s.piece(i).least()
		parts[i] = s.piece(i).draw(r, each, least+spare)
		if k >= s.low && parts[i].value == "" {
			order = order[:k]
			break
		}
		spare -= utf8.RuneCountInString(parts[i].value) - least
	}
	slices.Sort(order)
	kept := make([]Tree[string], len(order))
	for k, i := range order {
		kept[k] = parts[i]
	}
	return s.joined(kept)
}

func (s *series) joined(parts []Tree[string]) Tree[string] {
	return mapTree(sliceTree(parts, s.low, nil), func(p []string) string { return strings.Join(p, "") })
}

// step is a place in the text after done pieces. Past low of them, a series
// without a limit stops counting.
type step struct{ done, at int }

// walk returns every step that a match starting at from can take, in the
// order found, and the step before each.
func (s *series) walk(t *reader, from int) ([]step, map[step]step) {
	steps, before := []step{{0, from}}, map[step]step{{0, from}: {}}
	for i := 0; i < len(steps); i++ {
		now := steps[i]
		if now.done == s.high {
			continue
		}
		next := now.done + 1
		if s.high < 0 {
			next = min(next, s.low)
		}
		for _, to := range t.ends(s.piece(now.done), now.at) {
			if _, ok := before[step{next, to}]; !ok {
				before[step{next, to}] = now
				steps = append(steps, step{next, to})
			}
		}
	}
	return steps, before
}

func (s *series) ends(t *reader, from int) []int {
	var all []int
	steps, _ := s.walk(t, from)
	for _, p := range steps {
		if p.done >= s.low {
			all = append(all, p.at)
		}
	}
	return all
}

func (s *series) tree(t *reader, from, to int) Tree[string] {
	steps, before := s.walk(t, from)
	now := steps[slices.IndexFunc(steps, func(p step) bool { return p.done >= s.low && p.at == to })]
	var parts []Tree[string]
	for now != (step{0, from}) {
		last := before[now]
		parts = append(parts, s.piece(last.done).tree(t, last.at, now.at))
		now = last
	}
	slices.Reverse(parts)
	return s.joined(parts)
}
