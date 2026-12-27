package gen

import "strings"

const (
	letter   = "abcdefghijklmnopqrstuvwxyz"
	digit    = "0123456789"
	alphanum = letter + digit
)

// Domain draws domain names such as ab3.x-9.org, in lower case: one or two
// labels of up to 12 characters, then an ending of two or three letters. As
// RFC 1034 and RFC 1123 ask, a label starts and ends with a letter or a
// digit. None starts with xn--, which marks an encoded international name.
//
// It shrinks toward a.aa. It takes back longer names too, up to the limits
// of the DNS: 63 characters for a label and 253 for the name.
func Domain() Arbitrary[string] {
	type name struct {
		Labels []string
		Ending string
	}
	names := func(labels, label, ending int) Arbitrary[name] {
		return StructOf[name](
			Slice(Filter(String(oneRune(alphanum+"-"), 1, label), isLabel), 1, labels),
			String(oneRune(letter), 2, ending))
	}
	return named("gen.Domain", MapBack(draws(names(2, 12, 3), names(127, 63, 63)), func(n name) string {
		return strings.Join(n.Labels, ".") + "." + n.Ending
	}, func(s string) (name, bool) {
		dot := strings.LastIndexByte(s, '.')
		if dot < 0 || len(s) > 253 {
			return name{}, false
		}
		return name{strings.Split(s[:dot], "."), s[dot+1:]}, true
	}))
}

func isLabel(s string) bool {
	return !strings.HasPrefix(s, "-") && !strings.HasSuffix(s, "-") && !strings.HasPrefix(s, "xn--")
}

// EmailAddress draws email addresses such as b.x+1@ab3.org, in lower case.
// The part before the @ is up to 11 words with dots between them. A word has
// letters, digits and any of !#$%&'*+-/=?^_`{|}~, which RFC 5322 allows
// without quotes. The part after the @ is a Domain.
//
// It shrinks toward a@a.aa. It takes back what RFC 5321 allows before the @
// in this form, up to 64 characters, and any domain that Domain takes back.
func EmailAddress() Arbitrary[string] {
	type address struct{ Local, Domain string }
	words := func(count, length int) Arbitrary[string] {
		word := String(oneRune(alphanum+"!#$%&'*+-/=?^_`{|}~"), 1, length)
		return MapBack(Slice(word, 1, count), func(v []string) string { return strings.Join(v, ".") }, func(s string) ([]string, bool) {
			return strings.Split(s, "."), true
		})
	}
	local := Filter(draws(words(11, 11), words(32, 64)), func(s string) bool { return len(s) <= 64 })
	return named("gen.EmailAddress", MapBack(StructOf[address](local, Domain()), func(a address) string {
		return a.Local + "@" + a.Domain
	}, func(s string) (address, bool) {
		local, domain, _ := strings.Cut(s, "@")
		return address{local, domain}, true
	}))
}

// draws draws from usual, whose values are all in legal, but takes back any
// value of legal.
func draws[T any](usual, legal Arbitrary[T]) Arbitrary[T] {
	usual.back = legal.back
	return usual
}
