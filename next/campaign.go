package goracle

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// draw is one history of a campaign and its shrink tree. A built base owes
// enters, and what names it when it misses one; its shrinks owe nothing.
type draw[H any] struct {
	sample[H]
	tree   gen.Tree[H]
	enters []string
	what   string
}

// sampleOf holds a drawn value, which is data or borrowed.
func sampleOf[H any](h H) sample[H] {
	_, err := data.EncodeTyped(h)
	return sample[H]{value: h, data: err == nil}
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
	n, bases, drawnFrom := c.runs, []draw[H](nil), seed
	// drawnBase says whether the bases past c.bases come from the run seed.
	drawnBase := false
	if k < len(c.grammar.Constructed) {
		if drawnBase = fixed && c.drawn(k) > 0; drawnBase {
			drawnFrom = c.runSeed()
		}
		var err error
		if bases, err = c.constructedBases(k, seed, drawnFrom); err != nil {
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
			if d, err = c.drawAt(seed, i); err != nil {
				return err
			}
		}
		reached, _, err := c.try(u, d)
		if err != nil {
			f := failure[H]{at: i, path: strconv.Itoa(i), last: d, err: err, seed: seed}
			if drawnBase && i >= c.bases {
				f.seed = drawnFrom
				f.note = fmt.Sprintf("Drawn base: history %d is base %d of constructed history %q drawn from the run's random seed %d (its GORACLE_SEED line), not from seed %d. The counterexample above is its full history, and the Replay line runs it with the run's seed; a rerun draws other bases, so it would hide this failure. Before you rerun, replay this history on the base commit: the Replay line, or the counterexample as a fixed history. If the base fails too, the failure is not this change's: file it with its full history, or find its issue, and do not block on it.",
					i, i, name, drawnFrom, seed)
			}
			return c.report(t, raw, name, fixed, f)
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
func (c *campaigns[H, P, E]) constructedBases(k int, seed, drawnFrom uint64) ([]draw[H], error) {
	d := c.drawn(k)
	if d == 0 {
		return c.built(k, seed, c.bases)
	}
	if seed == drawnFrom {
		return c.built(k, seed, c.bases+d)
	}
	own, err := c.built(k, seed, c.bases)
	if err != nil {
		return nil, err
	}
	drawn, err := c.built(k, drawnFrom, c.bases+d)
	if err != nil {
		return nil, err
	}
	return append(own, drawn[c.bases:]...), nil
}

// built builds count bases of construction k from the stream at seed plus
// k, in buildBases' three passes (oracle-property.ts lines 1847 to 1860):
// draw every base, build every history, then check every history as data
// and take it back. The first failure fails the unit before any history
// runs, so it has no path to replay.
func (c *campaigns[H, P, E]) built(k int, seed uint64, count int) ([]draw[H], error) {
	b := c.grammar.Constructed[k]
	fail := func(i int, err error) ([]draw[H], error) {
		return nil, fmt.Errorf("%s: constructed history %q, base %d at seed %d: %w", c.spec.ID, b.Name, i, seed, err)
	}
	bases := make([]sample[H], count)
	for i := range bases {
		tree, err := guard("draw", func() gen.Tree[H] { return c.grammar.Arbitrary.Draw(stream(seed+uint64(k), i), i) })
		if err != nil {
			return fail(i, err)
		}
		bases[i] = sampleOf(tree.Value())
	}
	draws := make([]draw[H], count)
	for i, base := range bases {
		h, err := guard("build", func() H {
			if base.data {
				return b.Build(clone(base.value))
			}
			return b.Build(base.value)
		})
		if err != nil {
			return fail(i, err)
		}
		draws[i] = draw[H]{sample: sample[H]{value: h, data: true}, enters: b.Enters, what: fmt.Sprintf("constructed history %q", b.Name)}
	}
	for i := range draws {
		var err error
		if draws[i].tree, err = c.takeBack(draws[i].value); err != nil {
			return fail(i, err)
		}
	}
	return draws, nil
}

// drawAt is draw i of the generated stream at seed.
func (c *campaigns[H, P, E]) drawAt(seed uint64, i int) (draw[H], error) {
	tree, err := guard("draw", func() gen.Tree[H] { return c.grammar.Arbitrary.Draw(stream(seed, i), i) })
	if err != nil {
		return draw[H]{}, fmt.Errorf("%s: history %d at seed %d: %w", c.spec.ID, i, seed, err)
	}
	return draw[H]{sample: sampleOf(tree.Value()), tree: tree}, nil
}

// try runs one history and decides it. A history that passes must then
// enter the states it owes. It returns the states a passing history
// reached.
func (p *property[H, P, E]) try(u *unitState, d draw[H]) (reach, kind, error) {
	j := p.exec(u, d.sample)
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
func (c *campaigns[H, P, E]) replay(t *testing.T, u *unitState, name string, k int) error {
	seed, path := c.runSeed(), c.col.config.replay.Path
	steps, _ := parsePath(path)
	var d draw[H]
	if k < len(c.grammar.Constructed) {
		bases, err := c.constructedBases(k, seed, seed)
		if err != nil {
			return err
		}
		if steps[0] >= len(bases) {
			return fmt.Errorf("%s: path %s selects base %d of constructed history %q, which runs %d bases", c.spec.ID, path, steps[0], name, len(bases))
		}
		d = bases[steps[0]]
	} else {
		var err error
		if d, err = c.drawAt(seed, steps[0]); err != nil {
			return err
		}
	}
	for n, j := range steps[1:] {
		child, ok, err := nth(d.tree, j)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s: path %s: the history at step %d has no shrink child %d", c.spec.ID, path, n+1, j)
		}
		d = draw[H]{sample: sampleOf(child.Value()), tree: child}
	}
	if _, _, err := c.try(u, d); err != nil {
		return c.report(t, "random seed: "+name, name, false, failure[H]{at: steps[0], path: path, last: d, err: err, seed: seed})
	}
	return nil
}

// nth is shrink child j of tree, or false when it has fewer children.
func nth[H any](tree gen.Tree[H], j int) (gen.Tree[H], bool, error) {
	var child gen.Tree[H]
	found, err := guard("shrink", func() bool {
		n := 0
		for c := range tree.Shrinks() {
			if n == j {
				child = c
				return true
			}
			n++
		}
		return false
	})
	return child, found, err
}

// failure is a failed campaign unit.
type failure[H any] struct {
	// at is the position of the first failing history, and path the
	// decisive one's path.
	at   int
	path string
	// last is the decisive history, and err its failure.
	last draw[H]
	err  error
	// seed is the Replay line's SEED, and note the drawn-base note.
	seed uint64
	note string
}

// report is f as a unit's failure: the decisive failure and its history,
// the drawn-base note, a Rerun line for a fixed-seed unit, and the Replay
// line, which runs the random unit of the same name at f's seed and path.
// A random unit has no Rerun line, because a rerun draws other histories.
func (c *campaigns[H, P, E]) report(t *testing.T, raw, name string, fixed bool, f failure[H]) error {
	var tail strings.Builder
	if f.note != "" {
		fmt.Fprintf(&tail, "\n%s", f.note)
	}
	if fixed {
		fmt.Fprintf(&tail, "\n%s", newCommand(nil, pattern(t.Name()), c.col.file).lines("Rerun"))
	}
	random, prefix := "random seed: "+name, c.col.config.prefix
	env := []setting{
		{name: prefix.Name(protocol.Seed), value: strconv.FormatUint(f.seed, 10)},
		{name: prefix.Name(protocol.Path), value: f.path},
		{name: prefix.Name(protocol.Property), value: c.spec.ID, quote: true},
		{name: prefix.Name(protocol.Unit), value: random, quote: true},
	}
	sibling := t.Name()[:strings.LastIndexByte(t.Name(), '/')+1] + final(random)
	fmt.Fprintf(&tail, "\n%s", newCommand(env, pattern(sibling), c.col.file).lines("Replay"))
	return fmt.Errorf("%s: %s failed on history %d.\nCounterexample: %s\n%w%s", c.spec.ID, raw, f.at, f.last.text(), f.err, tail.String())
}
