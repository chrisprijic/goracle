package gen

import (
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What RFC 3986 allows in each part of a URL, besides percent-encoding.
const (
	capital    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	inUserInfo = letter + capital + digit + "-._~!$&'()*+,;=:"
	inSegment  = inUserInfo + "@"
	inQuery    = inSegment + "/?" // and in a fragment
)

// WebURLOptions are the settings of WebURL. The zero value draws only a
// scheme, a domain and a path.
type WebURLOptions struct {
	ValidSchemes        []string // http and https when empty
	Authority           WebAuthorityOptions
	WithQueryParameters bool // some URLs have a ? and what follows it
	WithFragments       bool // some URLs have a # and what follows it
}

// WebURL draws URLs such as https://ab3.org/a/b?x=1#top. A part that
// options turn on is still missing from one URL in six.
//
//	gen.WebURL(gen.WebURLOptions{WithQueryParameters: true})
//
// It shrinks toward http://a.aa. It takes back any URL made of parts that
// options allow and their own functions take back. It panics when a scheme
// is not one by RFC 3986.
func WebURL(options WebURLOptions) Arbitrary[string] {
	schemes := options.ValidSchemes
	if len(schemes) == 0 {
		schemes = []string{"http", "https"}
	}
	for _, s := range schemes {
		if s == "" || !strings.Contains(letter+capital, s[:1]) || strings.Trim(s, letter+capital+digit+"+-.") != "" {
			panic("gen.WebURL: " + strconv.Quote(s) + " is not a scheme")
		}
	}
	type parts struct {
		Scheme, Authority, Path string
		Query, Fragment         *string
	}
	return named("gen.WebURL", MapBack(StructOf[parts](
		ConstantFrom(schemes...),
		WebAuthority(options.Authority),
		WebPath(),
		maybe(options.WithQueryParameters, WebQueryParameters()),
		maybe(options.WithFragments, WebFragments()),
	), func(p parts) string {
		s := p.Scheme + "://" + p.Authority + p.Path
		if p.Query != nil {
			s += "?" + *p.Query
		}
		if p.Fragment != nil {
			s += "#" + *p.Fragment
		}
		return s
	}, func(s string) (parts, bool) {
		var p parts
		s, p.Fragment = cutOptional(s, "#")
		s, p.Query = cutOptional(s, "?")
		scheme, rest, _ := strings.Cut(s, "://")
		path := len(rest)
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			path = i
		}
		p.Scheme, p.Authority, p.Path = scheme, rest[:path], rest[path:]
		return p, true
	}))
}

// WebAuthorityOptions are the settings of WebAuthority. The zero value draws
// only domains.
type WebAuthorityOptions struct {
	WithIPv4         bool // some hosts are an IPv4
	WithIPv6         bool // some hosts are an IPv6, in brackets
	WithIPv4Extended bool // some hosts are an IPv4Extended
	WithUserInfo     bool // some have a user, and an @ after it
	WithPort         bool // some have a : and a port
}

// WebAuthority draws the part of a URL that names the server, such as
// me@ab3.org:8080. Each kind of host that options allow is as likely as
// another. A user or a port that they turn on is still missing one time in
// six.
//
// It shrinks toward a.aa, within the kind of host that was drawn. It takes
// back any authority made of parts that options allow, with a port up to
// 65535 that does not start with a needless 0.
func WebAuthority(options WebAuthorityOptions) Arbitrary[string] {
	hosts := []Arbitrary[string]{Domain()}
	if options.WithIPv4 {
		hosts = append(hosts, IPv4())
	}
	if options.WithIPv6 {
		hosts = append(hosts, MapBack(IPv6(), func(s string) string { return "[" + s + "]" }, func(s string) (string, bool) {
			return strings.Trim(s, "[]"), true
		}))
	}
	if options.WithIPv4Extended {
		hosts = append(hosts, IPv4Extended())
	}
	type parts struct {
		User *string
		Host string
		Port *uint16
	}
	return named("gen.WebAuthority", MapBack(StructOf[parts](
		maybe(options.WithUserInfo, webText(inUserInfo, 10)),
		OneOf(hosts...),
		maybe(options.WithPort, Integer[uint16](0, math.MaxUint16)),
	), func(p parts) string {
		s := p.Host
		if p.User != nil {
			s = *p.User + "@" + s
		}
		if p.Port != nil {
			s += ":" + strconv.Itoa(int(*p.Port))
		}
		return s
	}, func(s string) (parts, bool) {
		var p parts
		if user, host, ok := strings.Cut(s, "@"); ok {
			p.User, s = &user, host
		}
		if i := strings.LastIndexByte(s, ':'); i > strings.LastIndexByte(s, ']') {
			// What is not a port does not map back to s, so MapBack refuses it.
			n, _ := strconv.ParseUint(s[i+1:], 10, 16)
			port := uint16(n)
			p.Port, s = &port, s[:i]
		}
		p.Host = s
		return p, true
	}))
}

// WebPath draws the path of a URL: empty, or segments that each follow a /.
// It draws a few long segments or many short ones. It shrinks toward the
// empty path and takes back any path of segments that WebSegment takes back.
func WebPath() Arbitrary[string] {
	short, long := webText(inSegment, 1), webText(inSegment, 10)
	return named("gen.WebPath", MapBack(
		draws(OneOf(Slice(long, 0, 1), Slice(short, 0, 10)), Slice(long, 0, math.MaxInt)),
		func(segments []string) string {
			var b strings.Builder
			for _, s := range segments {
				b.WriteString("/" + s)
			}
			return b.String()
		}, func(s string) ([]string, bool) {
			if s == "" {
				return nil, true
			}
			return strings.Split(s[1:], "/"), true
		}))
}

// WebSegment draws one segment of a URL's path, which may be empty: up to 10
// characters, some of them percent-encoded with digits in upper case. It
// takes back one of any length.
func WebSegment() Arbitrary[string] { return named("gen.WebSegment", webText(inSegment, 10)) }

// WebQueryParameters draws what follows the ? in a URL. It draws, shrinks
// and takes back as WebSegment does, with / and ? among the characters. It
// need not consist of keys and values.
func WebQueryParameters() Arbitrary[string] {
	return named("gen.WebQueryParameters", webText(inQuery, 10))
}

// WebFragments draws what follows the # in a URL, as WebQueryParameters
// does.
func WebFragments() Arbitrary[string] { return named("gen.WebFragments", webText(inQuery, 10)) }

// maybe draws nil or a pointer to a value of a, as Ptr does, or only nil
// when on is false.
func maybe[T any](on bool, a Arbitrary[T]) Arbitrary[*T] {
	if !on {
		return Constant[*T](nil)
	}
	return Ptr(a)
}

// cutOptional cuts s around the first sep. The part after it is nil when
// there is none.
func cutOptional(s, sep string) (string, *string) {
	if before, after, ok := strings.Cut(s, sep); ok {
		return before, &after
	}
	return s, nil
}

// webText draws up to max characters of plain, and in one place of eleven any
// character, percent-encoded. It takes back a text of any length.
func webText(plain string, max int) Arbitrary[string] {
	char := OneOf(
		Weight(10, MapBack(oneRune(plain), func(c rune) string { return string(c) }, func(s string) (rune, bool) {
			c, _ := utf8.DecodeRuneInString(s)
			return c, true
		})),
		MapBack(Rune(), encodePercent, func(s string) (rune, bool) {
			raw, _ := url.PathUnescape(s)
			c, _ := utf8.DecodeRuneInString(raw)
			return c, true
		}),
	)
	return MapBack(draws(Slice(char, 0, max), Slice(char, 0, math.MaxInt)), func(chars []string) string {
		return strings.Join(chars, "")
	}, func(s string) ([]string, bool) {
		var chars []string
		for len(s) > 0 {
			n := webChar(s)
			chars, s = append(chars, s[:n]), s[n:]
		}
		return chars, true
	})
}

// webChar is the length of the character that s starts with.
func webChar(s string) int {
	if s[0] != '%' {
		return 1
	}
	var raw []byte
	n := 0
	for len(s) >= n+3 && s[n] == '%' && !utf8.FullRune(raw) {
		b, _ := strconv.ParseUint(s[n+1:n+3], 16, 8)
		raw = append(raw, byte(b))
		n += 3
	}
	return max(n, 1)
}

func encodePercent(c rune) string {
	var b strings.Builder
	for _, x := range []byte(string(c)) {
		b.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(x)|1<<8, 16))[1:])
	}
	return b.String()
}
