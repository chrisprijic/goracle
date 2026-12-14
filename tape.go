package goracle

import (
	"math/bits"
	"math/rand/v2"
	"slices"
)

// Tape supplies deterministic choices. A short fuzz input has an implicit
// tail of zeros. Generators must bound their loops independently of the draws.
type Tape struct {
	data   []byte
	source *rand.Rand
	pos    int
}

// Intn draws an integer in [0,n). It consumes the minimum whole number
// of bytes and reduces the result modulo n. The distribution can be biased.
func (t *Tape) Intn(n int) int {
	if n <= 0 {
		panic("Intn requires a positive bound")
	}
	width := (bits.Len(uint(n-1)) + 7) / 8
	var value uint
	for range width {
		if t.pos >= 65536 {
			panic("generator exceeded 65536 bytes")
		}
		if t.source != nil {
			t.data = append(t.data, byte(t.source.Uint64()))
		}
		value <<= 8
		if t.pos < len(t.data) {
			value |= uint(t.data[t.pos])
		}
		t.pos++
	}
	return int(value % uint(n))
}

func (t *Tape) Bool() bool { return t.Intn(2) == 1 }

func shrink(data []byte, accepts func([]byte) bool) {
	budget := 512
	try := func(b []byte) bool {
		budget--
		if !accepts(b) {
			return false
		}
		data = b
		return true
	}
	for size := len(data); size > 0 && budget > 0; size /= 2 {
		for i := 0; i+size <= len(data) && budget > 0; {
			if !try(slices.Delete(slices.Clone(data), i, i+size)) {
				i += size
			}
		}
	}
	for i := 0; i < len(data) && budget > 0; i++ {
		for b := 0; b < int(data[i]) && budget > 0; b++ {
			next := slices.Clone(data)
			next[i] = byte(b)
			if try(next) {
				break
			}
		}
	}
}
