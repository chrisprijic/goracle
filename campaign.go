package goracle

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

// draw is one history of a campaign and its shrink tree. A built base owes
// enters, and what names it when it misses one; its shrinks owe nothing.
type draw[H any] struct {
	sample[H]
	tree   gen.Tree[H]
	enters []string
	what   string
}

// sampleOf holds a drawn value, which is data or borrowed. Only a value
// the data domain rejects is borrowed: one past the codec's limits fails
// as setup with the limit error, and the sample, borrowed, only prints it.
func sampleOf[H any](h H) (sample[H], error) {
	_, err := data.EncodeTyped(h)
	s := sample[H]{value: h, data: err == nil}
	if errors.Is(err, data.ErrLimit) {
		return s, dataError("history", err)
	}
	return s, nil
}

// campaign runs one campaign unit at seed: construction k's bases, or past
// the last construction the generated draws. It judges each history in
// order and prints the unit's reach counts when every one passed in time.
// A fixed-seed unit's drawn bases come from the run seed.
func (c *campaigns[H, P, E]) campaign(t *testing.T, u *unitState, name string, k int, seed uint64, fixed bool) error {
	raw := "random seed: " + name
	if fixed {
		raw = fmt.Sprintf("fixed seed %d: %s", seed, name)
	}
	u.seed = &seed
	n, bases, drawnFrom := c.runs, []draw[H](nil), seed
	// drawnBase says whether the bases past c.bases come from the run seed.
	drawnBase := false
	if k < len(c.grammar.Constructed) {
		if drawnBase = fixed && c.drawn(k) > 0; drawnBase {
			drawnFrom = c.runSeed()
		}
		var err error
		if bases, err = c.constructedBases(u, k, seed, drawnFrom); err != nil {
			return err
		}
		n = len(bases)
	}
	counts := make(map[string]int)
	for name := range c.declared {
		counts[name] = 0
	}
	for i := range n {
		if u.expired() {
			return nil
		}
		var d draw[H]
		if bases != nil {
			d = bases[i]
		} else {
			var err error
			if d, err = c.drawAt(u, seed, i); err != nil {
				return err
			}
		}
		f := failure[H]{at: i, path: strconv.Itoa(i), last: d, seed: seed}
		drawn := drawnBase && i >= c.bases
		if drawn {
			f.seed = drawnFrom
		}
		d.replay = c.replayLine(t, name, f.seed, f.path)
		reached, k, err := c.try(u, d)
		if u.expired() {
			return nil
		}
		if err != nil {
			f.err = err
			if drawn {
				f.note = fmt.Sprintf("Drawn base: history %d is base %d of constructed history %q drawn from the run's random seed %d (its GORACLE_SEED line), not from seed %d. The counterexample above is its full history, and the Replay line runs it with the run's seed; a rerun draws other bases, so it would hide this failure. Before you rerun, replay this history on the base commit: the Replay line, or the counterexample as a fixed history. If the base fails too, the failure is not this change's: file it with its full history, or find its issue, and do not block on it.",
					i, i, name, drawnFrom, seed)
			}
			report := func(f failure[H]) error { return c.report(t, u, raw, name, fixed, f) }
			return c.shrink(u, f, k, report)
		}
		for _, s := range reached {
			counts[s]++
		}
	}
	if !u.expired() {
		fmt.Printf("%s %s reach %s\n", c.spec.ID, raw, countsText(counts))
	}
	return nil
}

// constructedBases are construction k's bases in a unit at seed whose
// drawn bases come from drawnFrom (oracle-property.ts lines 2650 to 2659).
// When the two differ, the first bases at drawnFrom are built and checked
// too, then dropped, as upstream builds them.
func (c *campaigns[H, P, E]) constructedBases(u *unitState, k int, seed, drawnFrom uint64) ([]draw[H], error) {
	d := c.drawn(k)
	if d == 0 {
		return c.built(u, k, seed, 0, c.bases)
	}
	if seed == drawnFrom {
		return c.built(u, k, seed, 0, c.bases+d)
	}
	own, err := c.built(u, k, seed, 0, c.bases)
	if err != nil {
		return nil, err
	}
	drawn, err := c.built(u, k, drawnFrom, 0, c.bases+d)
	if err != nil {
		return nil, err
	}
	return append(own, drawn[c.bases:]...), nil
}

// built builds bases from up to but not including to of construction k
// from the stream at seed plus k. The first failure fails the unit before
// any history runs, so it has no path to replay.
func (c *campaigns[H, P, E]) built(u *unitState, k int, seed uint64, from, to int) ([]draw[H], error) {
	draws, i, err := c.build(u, k, seed+uint64(k), from, to)
	if err != nil {
		return nil, fmt.Errorf("%s: constructed history %q, base %d at seed %d: %w", c.spec.ID, c.grammar.Constructed[k].Name, from+i, seed, err)
	}
	return draws, nil
}

// build builds bases from up to but not including to of construction k
// from the stream at seed, in buildBases' three passes (oracle-property.ts
// lines 1847 to 1860): draw every base, build every history, then check
// every history as data and take it back. On failure it returns the
// failing base's offset from from. Past the unit's deadline it starts no
// draw, build or take-back.
func (c *campaigns[H, P, E]) build(u *unitState, k int, seed uint64, from, to int) ([]draw[H], int, error) {
	b := c.grammar.Constructed[k]
	bases := make([]sample[H], to-from)
	for i := range bases {
		tree, err := callback(u, "draw", func() gen.Tree[H] { return c.grammar.Arbitrary.Draw(stream(seed, from+i), from+i) })
		if err == nil {
			bases[i], err = sampleOf(tree.Value())
		}
		if err != nil {
			return nil, i, err
		}
	}
	draws := make([]draw[H], len(bases))
	for i, base := range bases {
		h, err := callback(u, "build", func() H {
			if base.data {
				return b.Build(clone(base.value))
			}
			return b.Build(base.value)
		})
		if err != nil {
			return nil, i, err
		}
		draws[i] = draw[H]{sample: sample[H]{value: h, data: true}, enters: b.Enters, what: fmt.Sprintf("constructed history %q", b.Name)}
	}
	for i := range draws {
		var err error
		if draws[i].tree, err = c.takeBack(u, draws[i].value); err != nil {
			return nil, i, err
		}
	}
	return draws, 0, nil
}

// drawAt is draw i of the generated stream at seed. Past the unit's
// deadline it draws nothing.
func (c *campaigns[H, P, E]) drawAt(u *unitState, seed uint64, i int) (draw[H], error) {
	tree, err := callback(u, "draw", func() gen.Tree[H] { return c.grammar.Arbitrary.Draw(stream(seed, i), i) })
	var s sample[H]
	if err == nil {
		s, err = sampleOf(tree.Value())
	}
	if err != nil {
		return draw[H]{}, fmt.Errorf("%s: history %d at seed %d: %w", c.spec.ID, i, seed, err)
	}
	return draw[H]{sample: s, tree: tree}, nil
}

// try runs one history and decides it. A history that passes must then
// enter the states it owes. It returns the states a passing history
// reached.
func (p *property[H, P, E]) try(u *unitState, d draw[H]) (reach, kind, error) {
	j := p.exec(u, d.sample, p.spec.Driver, nil)
	if k, err := p.decide(j, d.sample); err != nil {
		return nil, k, err
	}
	missing := slices.DeleteFunc(slices.Clone(d.enters), func(s string) bool { return slices.Contains(j.reached, s) })
	if len(missing) > 0 {
		return nil, kindEnters, &ReachError{Property: p.spec.ID, History: d.what, Missing: missing, Entered: slices.Sorted(slices.Values(j.reached))}
	}
	return j.reached, "", nil
}

// replay judges once the history that SEED and PATH select in this random
// unit's stream, at the run seed, and never shrinks it. The first segment
// is the base or draw, and each later one the index of a shrink child.
// Of a constructed history it builds only the base the path selects.
func (c *campaigns[H, P, E]) replay(t *testing.T, u *unitState, name string, k int) error {
	seed, path := c.runSeed(), c.col.config.replay.Path
	u.seed, u.path = &seed, path
	steps, _ := parsePath(path)
	var d draw[H]
	if k < len(c.grammar.Constructed) {
		if steps[0] >= c.bases+c.drawn(k) {
			return fmt.Errorf("%s: path %s selects base %d of constructed history %q, which runs %d bases", c.spec.ID, path, steps[0], name, c.bases+c.drawn(k))
		}
		bases, err := c.built(u, k, seed, steps[0], steps[0]+1)
		if err != nil {
			return err
		}
		d = bases[0]
	} else {
		var err error
		if d, err = c.drawAt(u, seed, steps[0]); err != nil {
			return err
		}
	}
	for n, j := range steps[1:] {
		child, ok, err := nth(u, d.tree, j)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s: path %s: the history at step %d has no shrink child %d", c.spec.ID, path, n+1, j)
		}
		s, err := sampleOf(child.Value())
		if err != nil {
			return fmt.Errorf("%s: path %s: %w", c.spec.ID, path, err)
		}
		d = draw[H]{sample: s, tree: child}
	}
	d.replay = c.replayLine(t, name, seed, path)
	if _, k, err := c.try(u, d); err != nil {
		u.accept(k, err)
		return c.report(t, u, "random seed: "+name, name, false, failure[H]{at: steps[0], path: path, last: d, err: err, seed: seed})
	}
	return nil
}

// nth is shrink child j of tree, or false when it has fewer children.
// Past the unit's deadline it asks the tree for no further child.
func nth[H any](u *unitState, tree gen.Tree[H], j int) (gen.Tree[H], bool, error) {
	var child gen.Tree[H]
	found, err := callback(u, "shrink", func() bool {
		n := 0
		for c := range tree.Shrinks() {
			if n == j {
				child = c
				return true
			}
			if u.expired() {
				return false
			}
			n++
		}
		return false
	})
	return child, found, err
}
