package gen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// UUID draws UUIDs of the given versions, or of versions 1 to 8 when there
// are none, in lower case:
//
//	gen.UUID(4, 7)
//
// All but the digit of the version and the variant is random: a time in a
// drawn UUID can be any time. The first and the last of versions come up
// more often than those between them, because edge draws choose them, as in
// fast-check. It shrinks toward zeros and the first of versions. Map it to a
// UUID library's own type with that library's parser.
//
// It takes back a UUID that it can draw, in lower case. It panics when a
// version is not in [1, 15] or is there twice.
func UUID(versions ...int) Arbitrary[string] {
	const who = "gen.UUID"
	if len(versions) == 0 {
		versions = []int{1, 2, 3, 4, 5, 6, 7, 8}
	}
	versions = slices.Clone(versions)
	for i, v := range versions {
		if v < 1 || v > 15 {
			panic(who + ": version " + strconv.Itoa(v) + " is outside [1, 15]")
		}
		if slices.Contains(versions[:i], v) {
			panic(who + ": version " + strconv.Itoa(v) + " is there twice")
		}
	}
	// bits are the four words of a UUID. Mid holds the index of the version
	// and then its low 12 bits, so that these shrink before the ones after.
	type bits struct{ Low, Mid, High, Last uint32 }
	word := Integer[uint32](0, 1<<32-1)
	words := StructOf[bits](word, Integer(0, uint32(len(versions)<<28-1)), Integer[uint32](0x8000_0000, 0xBFFF_FFFF), word)
	return named(who, MapBack(words, func(b bits) string {
		return fmt.Sprintf("%08x-%04x-%x%03x-%04x-%04x%08x",
			b.Low, b.Mid&0xFFFF, versions[b.Mid>>28], b.Mid>>16&0xFFF, b.High>>16, b.High&0xFFFF, b.Last)
	}, func(s string) (bits, bool) {
		if len(s) != 36 {
			return bits{}, false
		}
		// What this misreads does not map back to s, so MapBack refuses it.
		hex := func(digits string) uint32 {
			n, _ := strconv.ParseUint(digits, 16, 32)
			return uint32(n)
		}
		version := uint32(slices.Index(versions, int(hex(s[14:15]))))
		return bits{hex(s[:8]), version<<28 | hex(s[15:18]+s[9:13]), hex(s[19:23] + s[24:28]), hex(s[28:])}, true
	}))
}

// ULID draws ULIDs, the 26 characters of a 48-bit time and 80 random bits,
// in upper case. The time can be any time. It shrinks toward zeros, and
// takes back any ULID in upper case.
func ULID() Arbitrary[string] {
	type bits struct{ Time, High, Low uint64 }
	return named("gen.ULID", MapBack(
		StructOf[bits](Integer[uint64](0, 1<<48-1), Integer[uint64](0, 1<<40-1), Integer[uint64](0, 1<<40-1)),
		func(b bits) string { return base32(b.Time, 10) + base32(b.High, 8) + base32(b.Low, 8) },
		func(s string) (bits, bool) {
			if len(s) != 26 {
				return bits{}, false
			}
			return bits{fromBase32(s[:10]), fromBase32(s[10:18]), fromBase32(s[18:])}, true
		}))
}

// crockford is the alphabet of a ULID: no I, L, O or U.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

func base32(n uint64, width int) string {
	b := make([]byte, width)
	for i := range slices.Backward(b) {
		b[i] = crockford[n%32]
		n /= 32
	}
	return string(b)
}

// fromBase32 undoes base32. A character outside the alphabet counts as some
// digit, which base32 then does not write back.
func fromBase32(s string) uint64 {
	var n uint64
	for i := range len(s) {
		n = n*32 + uint64(max(strings.IndexByte(crockford, s[i]), 0))
	}
	return n
}
