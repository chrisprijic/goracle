package gen

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// IPv4 draws IPv4 addresses such as 192.0.2.1, any of the 2 to the 32nd. It
// shrinks toward 0.0.0.0 and takes back any address in this form.
func IPv4() Arbitrary[string] {
	octets := Slice(Integer[byte](0, 255), 4, 4)
	return named("gen.IPv4", MapBack(octets, func(b []byte) string {
		return netip.AddrFrom4([4]byte(b)).String()
	}, func(s string) ([]byte, bool) {
		addr, err := netip.ParseAddr(s)
		return addr.AsSlice(), err == nil
	}))
}

// IPv4Extended draws IPv4 addresses in the forms that browsers accept: one
// to four numbers, each decimal, octal after a 0, or hexadecimal after 0x.
// The last number stands for all the bytes that are left, so 127.1 and
// 0x7f000001 are both 127.0.0.1. net/netip takes only the form of IPv4.
//
// It shrinks each number to decimal and toward zero, and keeps how many
// there are. It takes back an address in one of these forms, with
// hexadecimal digits in lower case and no zeros that change nothing.
// Browsers also accept those, as in 0X7F.0001.
func IPv4Extended() Arbitrary[string] {
	byte1, byte2, byte3, byte4 := number(1<<8-1), number(1<<16-1), number(1<<24-1), number(1<<32-1)
	return named("gen.IPv4Extended", OneOf(
		joinedBy(".", byte1, byte1, byte1, byte1),
		joinedBy(".", byte1, byte1, byte2),
		joinedBy(".", byte1, byte3),
		byte4,
	))
}

// number draws the numbers up to max, written in one of three bases.
func number(max uint32) Arbitrary[string] {
	type written struct {
		Base  int
		Value uint32
	}
	prefix := map[int]string{10: "", 8: "0", 16: "0x"}
	return MapBack(StructOf[written](ConstantFrom(10, 8, 16), Integer(0, max)), func(w written) string {
		return prefix[w.Base] + strconv.FormatUint(uint64(w.Value), w.Base)
	}, func(s string) (written, bool) {
		base := 10
		if strings.HasPrefix(s, "0x") {
			base = 16
		} else if len(s) > 1 && s[0] == '0' {
			base = 8
		}
		// What does not parse does not map back to s, so MapBack refuses it.
		n, _ := strconv.ParseUint(s[len(prefix[base]):], base, 32)
		return written{base, uint32(n)}, true
	})
}

// IPv6 draws IPv6 addresses in every form of RFC 3986: groups with or
// without leading zeros, one :: that stands for at least one group of
// zeros, and an IPv4 address in place of the last two groups. Letters are
// in lower case, and there is no zone. net/netip parses every one, and may
// write it another way.
//
// It shrinks within the form that was drawn, and takes back any address in
// one of these forms.
func IPv6() Arbitrary[string] {
	group := String(oneRune("0123456789abcdef"), 1, 4)
	// last draws n groups and then 32 bits: two more groups, or IPv4.
	last := func(n int) Arbitrary[[]string] {
		groups := slices.Repeat([]Arbitrary[string]{group}, n)
		return OneOf(each(append(groups, group, group)...), each(append(groups, IPv4())...))
	}
	type halves struct{ Before, After []string }
	// around draws up to most groups before the ::, and after what follows.
	around := func(most int, after Arbitrary[[]string]) Arbitrary[string] {
		return MapBack(StructOf[halves](Slice(group, 0, most), after), func(h halves) string {
			return strings.Join(h.Before, ":") + "::" + strings.Join(h.After, ":")
		}, func(s string) (halves, bool) {
			before, after, ok := strings.Cut(s, "::")
			return halves{fields(before), fields(after)}, ok
		})
	}
	return named("gen.IPv6", OneOf(
		MapBack(last(6), func(groups []string) string { return strings.Join(groups, ":") }, func(s string) ([]string, bool) {
			return strings.Split(s, ":"), true
		}),
		around(0, last(5)),
		around(1, last(4)),
		around(2, last(3)),
		around(3, last(2)),
		around(4, last(1)),
		around(5, last(0)),
		around(6, each(group)),
		around(7, each[string]()),
	))
}

// fields splits s at each colon. An empty s has none.
func fields(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ":")
}

// each draws a slice with one value from each of parts, in order.
func each[T any](parts ...Arbitrary[T]) Arbitrary[[]T] {
	parts = slices.Clone(parts)
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand, bias int) Tree[[]T] {
			elems := make([]Tree[T], len(parts))
			for i, p := range parts {
				elems[i] = p.draw(r, bias)
			}
			return sliceTree(elems, len(elems), nil)
		},
		back: func(v []T) (Tree[[]T], error) {
			if len(v) != len(parts) {
				return Tree[[]T]{}, refuse("gen.Slice", "length "+strconv.Itoa(len(v))+" is not "+strconv.Itoa(len(parts)))
			}
			elems := make([]Tree[T], len(parts))
			for i, p := range parts {
				t, err := p.TakeBack(v[i])
				if err != nil {
					return Tree[[]T]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				elems[i] = t
			}
			return sliceTree(elems, len(elems), nil), nil
		},
	}
}

// joinedBy draws one string from each of parts and puts sep between them.
// No part may draw sep.
func joinedBy(sep string, parts ...Arbitrary[string]) Arbitrary[string] {
	return MapBack(each(parts...), func(v []string) string { return strings.Join(v, sep) }, func(s string) ([]string, bool) {
		return strings.Split(s, sep), true
	})
}

// oneRune draws a character of an ASCII alphabet, and shrinks toward its
// first.
func oneRune(alphabet string) Arbitrary[rune] {
	return MapBack(Integer(0, len(alphabet)-1), func(i int) rune { return rune(alphabet[i]) }, func(c rune) (int, bool) {
		return strings.IndexRune(alphabet, c), true // or -1, which Integer refuses
	})
}
