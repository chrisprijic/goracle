package gen

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// JSONValue draws what encoding/json decodes into an any: nil, a bool, a
// float64, a string, or a []any or map[string]any of up to 5 of these.
// Strings and keys have up to 10 printable ASCII characters. depth is how
// many arrays and objects may sit inside each other, as in Recursive.
//
// It shrinks to the values inside it, and then as its parts do. It takes
// back any such value within depth, with strings of any characters and
// objects of any size. It panics when depth is negative.
func JSONValue(depth int) Arbitrary[any] {
	const who = "gen.JSONValue"
	if depth < 0 {
		panic(who + ": depth " + strconv.Itoa(depth) + " is negative")
	}
	text := draws(String(PrintableASCII(), 0, 10), String(Rune(), 0, math.MaxInt))
	scalar := OneOf(
		Constant[any](nil),
		widen[any](Bool(), who),
		widen[any](Float(-math.MaxFloat64, math.MaxFloat64), who),
		widen[any](text, who),
	)
	return named(who, Recursive(scalar, func(self Arbitrary[any]) Arbitrary[any] {
		return OneOf(
			widen[any](draws(Slice(self, 0, 5), Slice(self, 0, math.MaxInt)), who),
			widen[any](draws(MapOf(text, self, 0, 5), MapOf(text, self, 0, math.MaxInt)), who),
		)
	}, depth))
}

// JSON draws the text of a JSONValue, without spaces between its parts. It
// takes back a text in the form it writes: no spaces, and the keys of each
// object in order.
func JSON(depth int) Arbitrary[string] {
	if depth < 0 {
		panic("gen.JSON: depth " + strconv.Itoa(depth) + " is negative")
	}
	return named("gen.JSON", MapBack(JSONValue(depth), func(v any) string {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(v); err != nil {
			panic(err) // every JSONValue has a text
		}
		return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	}, func(s string) (any, bool) {
		// The value of what is not JSON has another text, so MapBack refuses it.
		var v any
		_ = json.Unmarshal([]byte(s), &v)
		return v, true
	}))
}
