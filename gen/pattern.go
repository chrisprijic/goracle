package gen

import (
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
)

// piece is a compiled part of a regular expression.
type piece interface {
	runes() extent
	// draw draws a match of at most room runes, which is not empty when full
	// is true. room is at least runes().need(full).
	draw(r *rand.Rand, bias, room int, full bool) Tree[string]
	// link adds the steps that match this piece and then go to next, and
	// returns the first of them.
	link(m *matcher, next int) int
	// tree is the tree of the match that w took.
	tree(w *way) Tree[string]
}

// extent is how many runes the matches of a piece have: the fewest, the
// fewest of one that is not empty, and the most. some is endless when every
// match is empty, and most when there is no limit.
type extent struct{ least, some, most int }

const endless = math.MaxInt

func (e extent) runes() extent { return e }

// need is the fewest runes of a match, which is not empty when full is true.
func (e extent) need(full bool) int {
	if full {
		return e.some
	}
	return e.least
}

// split shares out n at random, at most limits[i] to each. A piece gets a
// share of the room, not all that the others left, or nearly every string
// would be as long as it may be.
func split(r *rand.Rand, n int, limits []int) []int {
	shares := make([]int, len(limits))
	for n > 0 {
		var open, cuts []int
		for i, limit := range limits {
			if shares[i] < limit {
				open, cuts = append(open, i), append(cuts, int(r.Uint64N(uint64(n)+1)))
			}
		}
		if len(open) == 0 {
			break
		}
		cuts[0] = n
		slices.Sort(cuts)
		n = 0
		for k, i := range open {
			cut := cuts[k]
			if k > 0 {
				cut -= cuts[k-1]
			}
			taken := min(cut, limits[i]-shares[i])
			shares[i] += taken
			n += cut - taken // for those still open
		}
	}
	return shares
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

func (c *class) runes() extent { return extent{1, 1, 1} }

func (c *class) draw(r *rand.Rand, _, _ int, _ bool) Tree[string] { return c.at(r.IntN(c.drawn)) }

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

func (c *class) link(m *matcher, next int) int { return m.add(step{class: c, next: []int{next}}) }

func (c *class) tree(w *way) Tree[string] {
	x := w.text[0]
	w.text = w.text[1:]
	return c.at(c.index(x))
}

// either matches what one of its branches matches.
type either struct {
	extent
	branches []piece
}

func newEither(branches []piece) *either {
	e := &either{extent{endless, endless, 0}, branches}
	for _, b := range branches {
		of := b.runes()
		e.least, e.some, e.most = min(e.least, of.least), min(e.some, of.some), max(e.most, of.most)
	}
	return e
}

func (e *either) draw(r *rand.Rand, bias, room int, full bool) Tree[string] {
	var fit []piece
	for _, b := range e.branches {
		if b.runes().need(full) <= room {
			fit = append(fit, b)
		}
	}
	return fit[r.IntN(len(fit))].draw(r, bias, room, full)
}

func (e *either) link(m *matcher, next int) int {
	var s step
	for _, b := range e.branches {
		s.next = append(s.next, b.link(m, next))
	}
	return m.add(s)
}

func (e *either) tree(w *way) Tree[string] { return e.branches[w.turn()].tree(w) }

// sequence matches each of its pieces once, in order.
type sequence struct {
	extent
	pieces []piece
}

func newSequence(pieces []piece) *sequence {
	s := &sequence{extent{0, endless, 0}, pieces}
	for _, p := range pieces {
		of := p.runes()
		s.least += of.least
		s.some = min(s.some, of.some)
		s.most += min(of.most, endless-s.most)
	}
	if s.least > 0 {
		s.some = s.least
	}
	return s
}

func (s *sequence) draw(r *rand.Rand, bias, room int, full bool) Tree[string] {
	chosen := -1 // the piece that must not be empty, when all of them can be
	if full && s.least == 0 {
		var fit []int
		for i, p := range s.pieces {
			if p.runes().some <= room {
				fit = append(fit, i)
			}
		}
		chosen = fit[r.IntN(len(fit))]
	}
	needs, limits := make([]int, len(s.pieces)), make([]int, len(s.pieces))
	for i, p := range s.pieces {
		needs[i] = p.runes().need(i == chosen)
		limits[i] = p.runes().most - needs[i]
		room -= needs[i]
	}
	shares := split(r, room, limits)
	parts := make([]Tree[string], len(s.pieces))
	for i, p := range s.pieces {
		parts[i] = p.draw(r, bias, needs[i]+shares[i], i == chosen)
	}
	return joinedTree(parts, len(parts))
}

func (s *sequence) link(m *matcher, next int) int {
	for _, p := range slices.Backward(s.pieces) {
		next = p.link(m, next)
	}
	return next
}

func (s *sequence) tree(w *way) Tree[string] {
	parts := make([]Tree[string], len(s.pieces))
	for i, p := range s.pieces {
		parts[i] = p.tree(w)
	}
	return joinedTree(parts, len(parts))
}

// repeat matches its piece from low to high times, or without a limit when
// high is -1. It never draws an empty turn. That would change nothing, use no
// room, and let nested repeats go on for ages.
type repeat struct {
	extent
	piece     piece
	low, high int
}

func newRepeat(p piece, low, high int) piece {
	of := p.runes()
	if high == 0 || of.some == endless {
		return newSequence(nil)
	}
	if of.least == 0 {
		low = 0 // an empty turn stands for each that is missing
	}
	most := endless
	if high > 0 && of.most <= endless/high {
		most = high * of.most
	}
	return &repeat{extent{low * of.least, max(low, 1) * of.some, most}, p, low, high}
}

func (p *repeat) draw(r *rand.Rand, bias, room int, full bool) Tree[string] {
	low, some := p.low, p.piece.runes().some
	if full {
		low = max(low, 1)
	}
	more := room/some - low
	if p.high >= 0 {
		more = min(more, p.high-low)
	}
	n, each := length(r, bias, low, low+more)
	shares := split(r, room-n*some, slices.Repeat([]int{p.piece.runes().most - some}, n))
	parts := make([]Tree[string], n)
	for i := range parts {
		parts[i] = p.piece.draw(r, each, some+shares[i], true)
	}
	return joinedTree(parts, p.low)
}

func (p *repeat) link(m *matcher, next int) int {
	first, needed := next, p.low
	if p.high < 0 {
		first = m.add(step{})
		m.steps[first].next = []int{p.piece.link(m, first), next}
		if needed > 0 {
			// The last needed turn is the loop's own piece. Linking it once
			// more would double the steps of every nested repeat.
			first = m.steps[first].next[0]
			needed--
		}
	}
	for range p.high - p.low {
		first = m.add(step{next: []int{p.piece.link(m, first), next}})
	}
	for range needed {
		first = p.piece.link(m, first)
	}
	return first
}

func (p *repeat) tree(w *way) Tree[string] {
	var parts []Tree[string]
	for i := 0; i != p.high && (i < p.low || w.turn() == 0); i++ {
		if t := p.piece.tree(w); t.value != "" {
			parts = append(parts, t)
		}
	}
	return joinedTree(parts, p.low)
}

// joinedTree is the tree of parts put together, which may lose parts down to
// least of them.
func joinedTree(parts []Tree[string], least int) Tree[string] {
	return mapTree(sliceTree(parts, least, nil), func(p []string) string { return strings.Join(p, "") })
}
