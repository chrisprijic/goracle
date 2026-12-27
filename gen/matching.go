package gen

import (
	"math/rand/v2"
	"regexp"
	"regexp/syntax"
	"strconv"
	"unicode"
	"unicode/utf8"
)

const matching = "gen.StringMatching"

// StringMatching draws strings of at most max runes that re matches, as
// fast-check's stringMatching does:
//
//	gen.StringMatching(regexp.MustCompile(`^v\d+\.\d+$`), 20)
//
// Without ^ and $ a match can be anywhere in a string, so the string has any
// text around it. The characters of a class are equally likely, and so are
// the branches of |, once Go has merged the starts they share: 0x1|0b1|7
// draws 7 half of the time. But a class that reaches the end of Unicode, such
// as . or [^a], draws its printable ASCII characters if it has any. With
// (?i) a character is any that Go's regexp holds equal to it: for k that is
// k, K or the Kelvin sign.
//
// re must come from regexp.Compile or MustCompile. A pattern of CompilePOSIX
// can mean something else, and Go gives no way to tell the two apart.
//
// It shrinks by deleting repeats, as Slice does, and by moving characters
// toward the first of their class. It stays within the branches drawn, and
// every shrink matches too. It takes back any valid UTF-8 of at most max
// runes that re matches.
//
// A saved path can name another string after a Go release that reads re
// differently, such as one that updates Unicode when re has \p{L}.
//
// It panics when no string of max runes or fewer matches, and when re has
// something it cannot draw: \b, \B, or a ^ or $ that is not at an end of re
// or of a branch there.
func StringMatching(re *regexp.Regexp, max int) Arbitrary[string] {
	if re == nil {
		panic(matching + ": nil re")
	}
	tree, err := syntax.Parse(re.String(), syntax.Perl)
	if err != nil {
		panic(matching + ": " + err.Error())
	}
	root := compile(pad(tree, loose, loose), re.String())
	if least := root.runes().least; least > max {
		panic(matching + ": max " + strconv.Itoa(max) + " is below " + strconv.Itoa(least) + ", the fewest runes that match " + re.String())
	}
	m := newMatcher(root)
	return Arbitrary[string]{
		draw: func(r *rand.Rand, bias int) Tree[string] { return root.draw(r, bias, max, false) },
		back: func(s string) (Tree[string], error) {
			if !utf8.ValidString(s) {
				return Tree[string]{}, refuse(matching, "the value is not valid UTF-8")
			}
			text := []rune(s)
			if len(text) > max {
				return Tree[string]{}, refuse(matching, "rune count "+strconv.Itoa(len(text))+" is outside "+span(0, max))
			}
			w := m.match(text)
			if w == nil {
				return Tree[string]{}, refuse(matching, "the value does not match "+re.String())
			}
			return root.tree(w), nil
		},
	}
}

// side says what may come before an expression, or after it.
type side int

const (
	inner side = iota // another part of the pattern
	loose             // any text, up to the end of the string
	tight             // nothing: this is the end of the string
)

// anyText matches what may surround a match, and lines the text before or
// after a line break.
var anyText = &syntax.Regexp{Op: syntax.OpStar, Sub: []*syntax.Regexp{{Op: syntax.OpAnyChar}}}

func concat(sub ...*syntax.Regexp) *syntax.Regexp {
	return &syntax.Regexp{Op: syntax.OpConcat, Sub: sub}
}

// pad returns an expression that matches a whole string where re matches
// inside one. It adds text on each loose side, and drops every ^ and $ at an
// end of the string. compile rejects those that stay.
func pad(re *syntax.Regexp, before, after side) *syntax.Regexp {
	empty, line := &syntax.Regexp{Op: syntax.OpEmptyMatch}, &syntax.Regexp{Op: syntax.OpLiteral, Rune: []rune{'\n'}}
	switch {
	case re.Op == syntax.OpCapture:
		return pad(re.Sub[0], before, after)
	case re.Op == syntax.OpAlternate:
		branches := make([]*syntax.Regexp, len(re.Sub))
		for i, s := range re.Sub {
			branches[i] = pad(s, before, after)
		}
		return &syntax.Regexp{Op: re.Op, Sub: branches}
	case re.Op == syntax.OpConcat:
		sub := re.Sub
		for len(sub) > 0 && sub[0].Op == syntax.OpBeginText && before != inner {
			sub, before = sub[1:], tight
		}
		for len(sub) > 0 && sub[len(sub)-1].Op == syntax.OpEndText && after != inner {
			sub, after = sub[:len(sub)-1], tight
		}
		if len(sub) == 0 {
			return pad(empty, before, after)
		}
		parts := make([]*syntax.Regexp, len(sub))
		for i, s := range sub {
			b, a := inner, inner
			if i == 0 {
				b = before
			}
			if i == len(sub)-1 {
				a = after
			}
			parts[i] = pad(s, b, a)
		}
		return concat(parts...)
	case re.Op == syntax.OpBeginText && before != inner:
		return pad(empty, tight, after)
	case re.Op == syntax.OpEndText && after != inner:
		return pad(empty, before, tight)
	case re.Op == syntax.OpBeginLine && before == tight, re.Op == syntax.OpEndLine && after == tight:
		return pad(empty, before, after)
	case re.Op == syntax.OpBeginLine && before == loose:
		return &syntax.Regexp{Op: syntax.OpAlternate, Sub: []*syntax.Regexp{pad(empty, tight, after), pad(concat(anyText, line), tight, after)}}
	case re.Op == syntax.OpEndLine && after == loose:
		return &syntax.Regexp{Op: syntax.OpAlternate, Sub: []*syntax.Regexp{pad(empty, before, tight), pad(concat(line, anyText), before, tight)}}
	}
	if before == loose {
		re = concat(anyText, re)
	}
	if after == loose {
		re = concat(re, anyText)
	}
	return re
}

// compile returns the piece that draws what re matches. source is the
// pattern, for a panic.
func compile(re *syntax.Regexp, source string) piece {
	sub := make([]piece, len(re.Sub))
	for i, s := range re.Sub {
		sub[i] = compile(s, source)
	}
	some := func(c *class) piece {
		if c.size == 0 {
			panic(matching + ": a part of " + source + " matches nothing")
		}
		return c
	}
	switch re.Op {
	case syntax.OpEmptyMatch:
		return newSequence(nil)
	case syntax.OpLiteral:
		for _, c := range re.Rune {
			same := []rune{c, c}
			if re.Flags&syntax.FoldCase != 0 {
				for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
					same = append(same, f, f)
				}
			}
			sub = append(sub, some(newClass(same)))
		}
		return newSequence(sub)
	case syntax.OpCharClass:
		return some(newClass(re.Rune))
	case syntax.OpAnyCharNotNL:
		return newClass([]rune{0, '\n' - 1, '\n' + 1, unicode.MaxRune})
	case syntax.OpAnyChar:
		return newClass([]rune{0, unicode.MaxRune})
	case syntax.OpCapture:
		return sub[0]
	case syntax.OpStar:
		return newRepeat(sub[0], 0, -1)
	case syntax.OpPlus:
		return newRepeat(sub[0], 1, -1)
	case syntax.OpQuest:
		return newRepeat(sub[0], 0, 1)
	case syntax.OpRepeat:
		return newRepeat(sub[0], re.Min, re.Max)
	case syntax.OpConcat:
		return newSequence(sub)
	case syntax.OpAlternate:
		return newEither(sub)
	case syntax.OpBeginText, syntax.OpEndText, syntax.OpBeginLine, syntax.OpEndLine:
		panic(matching + ": a ^ or $ inside " + source + " is not at an end of it")
	case syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		panic(matching + `: cannot draw \b or \B, which are in ` + source)
	}
	return some(&class{}) // OpNoMatch
}
