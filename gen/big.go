package gen

import (
	"encoding/binary"
	"math/big"
	"math/rand/v2"
	"time"
)

var one, two = big.NewInt(1), big.NewInt(2)

// BigInt draws integers in [min, max], which may be of any size. It draws
// and shrinks as Integer does, but an edge draw takes as many values next to
// zero, min or max as the distance it covers has decimal digits, as
// fast-check's bigInt does.
//
// A *big.Int other than zero is not data, so a history that holds one is
// replayed by its path but never saved. To save it, draw its text with
// MapBack over Slice, or two halves with Integer, and build the number in the
// Driver. It takes back any number in range. It panics when a bound is nil or
// min is above max.
func BigInt(min, max *big.Int) Arbitrary[*big.Int] {
	if min == nil || max == nil {
		panic("gen.BigInt: nil bound")
	}
	if min.Cmp(max) > 0 {
		panic("gen.BigInt: min " + min.String() + " is above max " + max.String())
	}
	min, max = new(big.Int).Set(min), new(big.Int).Set(max)
	goal := new(big.Int)
	if min.Sign() > 0 {
		goal = min
	} else if max.Sign() < 0 {
		goal = max
	}
	return Arbitrary[*big.Int]{
		draw: func(r *rand.Rand, bias int) Tree[*big.Int] {
			lo, hi := min, max
			if bias > 0 && min.Cmp(max) < 0 && r.IntN(bias) == 0 {
				lo, hi = bigEdge(r, min, max)
			}
			return bigTree(between(r, lo, hi), goal, goal, false)
		},
		back: func(v *big.Int) (Tree[*big.Int], error) {
			if v == nil {
				return Tree[*big.Int]{}, refuse("gen.BigInt", "the value is nil")
			}
			if v.Cmp(min) < 0 || v.Cmp(max) > 0 {
				return Tree[*big.Int]{}, refuse("gen.BigInt", v.String()+" is outside ["+min.String()+", "+max.String()+"]")
			}
			return bigTree(new(big.Int).Set(v), goal, goal, false), nil
		},
	}
}

// bigTree is the tree of v, whose children approach toward as those of
// Integer do. The value is a copy, so a caller that changes it changes no
// other value of the tree.
func bigTree(v, toward, goal *big.Int, bounded bool) Tree[*big.Int] {
	return Tree[*big.Int]{value: new(big.Int).Set(v), children: func(yield func(Tree[*big.Int]) bool) {
		gap := new(big.Int).Sub(v, toward)
		if bounded {
			if gap.CmpAbs(one) == 0 {
				yield(bigTree(toward, goal, goal, false))
				return
			}
			gap.Quo(gap, two)
		}
		last, known := toward, bounded
		for ; gap.Sign() != 0; gap.Quo(gap, two) {
			next := new(big.Int).Sub(v, gap)
			if !yield(bigTree(next, last, goal, known)) {
				return
			}
			last, known = next, true
		}
	}}
}

// between draws a number in [lo, hi], each as likely as another.
func between(r *rand.Rand, lo, hi *big.Int) *big.Int {
	width := new(big.Int).Sub(hi, lo)
	words := (width.BitLen() + 63) / 64
	b := make([]byte, 8*words)
	spare := uint(64*words - width.BitLen())
	for n := new(big.Int); ; { // more than half of the tries end it
		for i := range words {
			binary.BigEndian.PutUint64(b[8*i:], r.Uint64())
		}
		if n.SetBytes(b).Rsh(n, spare); n.Cmp(width) <= 0 {
			return n.Add(n, lo)
		}
	}
}

// bigEdge picks the run of values for an edge draw over [lo, hi], as edge
// does.
func bigEdge(r *rand.Rand, lo, hi *big.Int) (*big.Int, *big.Int) {
	run := func(from, to *big.Int) *big.Int {
		return big.NewInt(int64(len(new(big.Int).Sub(to, from).String())))
	}
	if zero := new(big.Int); lo.Sign() < 0 && hi.Sign() > 0 {
		below, above := run(lo, zero), run(zero, hi)
		switch n := r.IntN(6); {
		case n < 4:
			return below.Neg(below), above
		case n == 4:
			return above.Sub(hi, above), hi
		default:
			return lo, below.Add(lo, below)
		}
	}
	gap := run(lo, hi)
	if nearLo := r.IntN(3) < 2; nearLo == (lo.Sign() >= 0) {
		return lo, gap.Add(lo, gap)
	}
	return gap.Sub(hi, gap), hi
}

// Date draws times in [min, max] to the nanosecond, in UTC, wherever the
// bounds are. For another zone, map the time with In:
//
//	gen.Map(gen.Date(min, max), func(t time.Time) time.Time { return t.In(newYork) })
//
// Its edge draws fall next to 1970, min and max. It shrinks toward
// 1970-01-01T00:00:00Z, or the bound nearest to it.
//
// A time.Time other than the zero one is not data, so a history that holds
// one is replayed by its path but never saved. To save it, draw seconds with
// Integer and build the time in the Driver. It takes back any time in range that its UTC method
// returned. It panics when min is after max.
func Date(min, max time.Time) Arbitrary[time.Time] {
	if min.After(max) {
		panic("gen.Date: min " + min.Format(time.RFC3339Nano) + " is after max " + max.Format(time.RFC3339Nano))
	}
	const second = int64(time.Second)
	nanos := func(t time.Time) *big.Int { // since 1970
		n := new(big.Int).Mul(big.NewInt(t.Unix()), big.NewInt(second))
		return n.Add(n, big.NewInt(int64(t.Nanosecond())))
	}
	date := func(n *big.Int) time.Time {
		s, rest := new(big.Int).DivMod(n, big.NewInt(second), new(big.Int))
		return time.Unix(s.Int64(), rest.Int64()).UTC()
	}
	all := BigInt(nanos(min), nanos(max))
	return Arbitrary[time.Time]{
		draw: func(r *rand.Rand, bias int) Tree[time.Time] { return mapTree(all.draw(r, bias), date) },
		back: func(t time.Time) (Tree[time.Time], error) {
			if t != date(nanos(t)) {
				return Tree[time.Time]{}, refuse("gen.Date", "the time is not in UTC; use its UTC method")
			}
			if t.Before(min) || t.After(max) {
				return Tree[time.Time]{}, refuse("gen.Date", t.Format(time.RFC3339Nano)+" is outside ["+min.Format(time.RFC3339Nano)+", "+max.Format(time.RFC3339Nano)+"]")
			}
			tree, err := all.back(nanos(t))
			return mapTree(tree, date), err
		},
	}
}
