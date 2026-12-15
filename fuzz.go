package goracle

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// Fuzz is a native Go fuzz target for discovery. Each input selects one
// history and judges it as RunOne does. For a generated source the input's
// bytes feed the arbitrary's random draws, eight per value, and a fixed
// stream continues after them, so an input always draws the same history.
// For an enumerated source the bytes pick a case. A failure fails the fuzz
// test with the judged history. Once understood, that history belongs in
// Generated.Fixed only when it printed whole, within 2,000 bytes, and the
// arbitrary takes it back. Otherwise the corpus entry keeps it, or RunOne
// judges it. Go keeps the corpus and minimizes a failing input, and its
// minimizer keeps any smaller input that fails, which may fail another
// way. Fuzz writes no evidence and earns no mutation credit. It skips
// itself under a manifest or gap run of the goracle command, under a saved
// replay, and under a path replay of the default prefix or the prefix the
// goracle command set. A project with its own prefix reads its Config
// first and skips during every path replay, its own ID's too, since Fuzz
// replays no path: if skip, _ := run.SkipsReplay(); skip { f.Skip() }.
func (p ResolvedProperty[H, P, E]) Fuzz(f *testing.F) {
	f.Helper()
	run, err := Config{}.Read()
	if err != nil {
		f.Fatal(err)
	}
	if run.manifest != "" || run.evidence != "" || run.saved != nil || run.replay.Path != "" {
		f.Skip("goracle: Fuzz stands aside while the goracle command collects or checks gaps, and during a replay")
	}
	c, err := p.compile()
	if err == nil {
		err = p.differences()
	}
	if err != nil {
		f.Fatal(err)
	}
	if c.cases != nil && len(c.cases.Cases) == 0 {
		f.Skip("goracle: the property has no cases")
	}
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		r := rand.New(&fuzzSource{b: b})
		var h H
		if c.cases != nil {
			h = c.cases.Cases[r.IntN(len(c.cases.Cases))]
		} else {
			tree, err := guard("draw", func() gen.Tree[H] { return c.grammar.Arbitrary.Draw(r, 0) })
			if err != nil {
				t.Fatal(err)
			}
			h = tree.Value()
		}
		err := c.runOne(t, h)
		if _, ok := errors.AsType[*ViolationError](err); err != nil && !ok {
			err = fmt.Errorf("%w\nHistory: %s", err, text(h))
		}
		if err != nil {
			t.Fatal(err)
		}
	})
}

// fuzzSource reads a fuzz input as little-endian values, zero-padding the
// last, then continues with a PCG of zero seed.
type fuzzSource struct {
	b    []byte
	rest rand.PCG
}

func (s *fuzzSource) Uint64() uint64 {
	if len(s.b) == 0 {
		return s.rest.Uint64()
	}
	var v [8]byte
	s.b = s.b[copy(v[:], s.b):]
	return binary.LittleEndian.Uint64(v[:])
}
