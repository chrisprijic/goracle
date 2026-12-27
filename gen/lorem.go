package gen

import (
	"slices"
	"strings"
)

// Lorem draws 1 to max words of the Lorem ipsum filler text, with a space
// between them, such as "sed amet aliquam". A word is drawn as often as the
// text holds it. It shrinks to fewer words, and a word to a common one. It
// takes back any string of that many of these words. It panics when max is
// below 1.
func Lorem(max int) Arbitrary[string] {
	lengths(1, max, "gen.Lorem")
	words, holds := lorem()
	plain := MapBack(words, func(w string) string { return strings.TrimSuffix(w, ",") }, func(w string) (string, bool) {
		if holds(w) {
			return w, true
		}
		return w + ",", true
	})
	return named("gen.Lorem", MapBack(Slice(plain, 1, max), func(words []string) string {
		return strings.Join(words, " ")
	}, func(s string) ([]string, bool) { return strings.Split(s, " "), true }))
}

// LoremSentences draws 1 to max sentences of the words that Lorem draws,
// such as "Tempus nulla ipsum massa, pellentesque. Amet justo." A sentence
// has 1 to 12 words, some with a comma after them. It shrinks to fewer
// sentences and to shorter ones, and takes back any text it can draw. It
// panics when max is below 1.
func LoremSentences(max int) Arbitrary[string] {
	lengths(1, max, "gen.LoremSentences")
	words, holds := lorem()
	sentence := MapBack(Slice(words, 1, 12), func(words []string) string {
		s := strings.TrimSuffix(strings.Join(words, " "), ",")
		return strings.ToUpper(s[:1]) + s[1:]
	}, func(s string) ([]string, bool) {
		if s == "" {
			return nil, false
		}
		words := strings.Split(strings.ToLower(s[:1])+s[1:], " ")
		if last := &words[len(words)-1]; !holds(*last) {
			*last += ","
		}
		return words, true
	})
	return named("gen.LoremSentences", MapBack(Slice(sentence, 1, max), func(sentences []string) string {
		return strings.Join(sentences, ". ") + "."
	}, func(s string) ([]string, bool) {
		return strings.Split(strings.TrimSuffix(s, "."), ". "), true
	}))
}

// lorem draws the words of the popular Lorem ipsum text, and holds tells
// whether a word is one of them. Some have a comma after them.
func lorem() (words Arbitrary[string], holds func(string) bool) {
	var all []string
	times := func(n int, text string) Arbitrary[string] {
		words := strings.Fields(text)
		all = append(all, words...)
		return Weight(n*len(words), ConstantFrom(words...))
	}
	words = OneOf(
		times(1, `consectetur tortor, dignissim congue, non, porttitor, nonummy
			molestie, est eleifend mi, arcu scelerisque vitae, consequat in, pretium
			volutpat pharetra tempor bibendum odio dui primis faucibus luctus posuere
			cubilia curae, hendrerit velit mauris, gravida ornare ut, pulvinar varius,
			turpis nibh, eros id aliquet quis lobortis consectetuer morbi vehicula
			tortor tellus, id, eu, quam feugiat, posuere, iaculis lectus, tristique
			mollis, nisl, vulputate sem vivamus placerat imperdiet cursus rutrum
			iaculis, augue, lacus`),
		times(2, `risus suspendisse lectus nec, ultricies sed, cras elementum ultrices
			maecenas massa, varius a, semper proin nec nisl amet duis congue libero
			vestibulum pede blandit sodales ante nibh ac aenean massa suscipit
			sollicitudin fusce tempus aliquam, nunc ullamcorper rhoncus metus faucibus,
			justo magna at tincidunt`),
		times(3, `ipsum dolor amet, elit euismod mi orci erat praesent egestas leo vel
			sapien integer curabitur convallis purus`),
		times(4, `lorem sit sed diam fermentum ut eu aliquam mauris vitae felis`),
		times(5, `adipiscing ligula enim pellentesque in augue et nulla`),
		times(6, `non`),
	)
	return words, func(w string) bool { return slices.Contains(all, w) }
}
