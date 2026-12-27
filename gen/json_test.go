package gen_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// nesting is how many arrays and objects sit inside each other in v.
func nesting(v any) int {
	deepest := -1
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			deepest = max(deepest, nesting(x))
		}
	case map[string]any:
		for _, x := range v {
			deepest = max(deepest, nesting(x))
		}
	default:
		return 0
	}
	return max(deepest, 0) + 1
}

func TestJSONValueDrawsWhatDecodingGives(t *testing.T) {
	const depth = 3
	values := gen.JSONValue(depth)
	seen := saw{}
	check := func(v any) {
		t.Helper()
		text, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var again any
		if err := json.Unmarshal(text, &again); err != nil || !reflect.DeepEqual(again, v) {
			t.Fatalf("%#v decodes as %#v, %v", v, again, err)
		}
		if got := mustBack(t, values, v).Value(); !reflect.DeepEqual(got, v) {
			t.Fatalf("%s comes back as %#v", text, got)
		}
	}
	for i := range 1000 {
		tree := values.Draw(stream(1, i), i)
		v := tree.Value()
		seen.note(fmt.Sprintf("%T", v), true)
		seen.note(fmt.Sprint("depth ", nesting(v)), true)
		if i%5 == 0 {
			check(v)
			for c := range tree.Shrinks() {
				check(c.Value())
			}
		}
	}
	if len(seen) != 6+depth+1 {
		t.Errorf("drew only %v", seen)
	}
}

func TestJSONValueTakesBackAnyValueWithinItsDepth(t *testing.T) {
	long := make([]any, 100)
	for i := range long {
		long[i] = strings.Repeat("Ærø\u2028\x00", i)
	}
	object := map[string]any{"naïve key, longer than ten characters": long}
	for i := range 20 {
		object[fmt.Sprint(i)] = float64(i)
	}
	values := gen.JSONValue(2)
	mustBack(t, values, any(object))
	for want, v := range map[string]any{
		"int":            1,
		"json.Number":    json.Number("1"),
		"depth":          []any{[]any{[]any{}}},
		"not valid UTF":  []any{"\xff"},
		"map[string]int": map[string]int{"a": 1},
	} {
		if _, err := values.TakeBack(v); err == nil || !strings.HasPrefix(err.Error(), "gen.JSONValue: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("taking back %#v gives the error %v, want one about %s", v, err, want)
		}
	}
}

func TestJSONDrawsTheTextOfAValue(t *testing.T) {
	texts := gen.JSON(2)
	plain := false
	roundTrips(t, texts, func(s string) error {
		plain = plain || strings.ContainsAny(s, "<>&")
		if !json.Valid([]byte(s)) {
			return fmt.Errorf("it is not JSON")
		}
		return nil
	})
	if !plain {
		t.Error("no text has <, > or & as it is")
	}
	for _, s := range []string{`null`, `{"a":[1,-2.5e-7,"é"],"b":{}}`, `"\n"`, `-0`} {
		if got := mustBack(t, texts, s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, texts, "gen.JSON", "", "{", "nul", `{"a": 1}`, " 1", "1\n", "1 2", `{"b":1,"a":2}`, `{"a":1,"a":2}`, "1.0", `"\u0041"`, "[[[]]]", "1e999")
}

func TestJSONShrinksToTheSmallestFailure(t *testing.T) {
	texts := gen.JSON(4)
	for want, fails := range map[string]func(string) bool{
		"null":      func(s string) bool { return strings.Contains(s, "null") },
		`{"":null}`: func(s string) bool { return strings.Contains(s, `:null`) },
		"[[]]":      func(s string) bool { return strings.HasPrefix(s, "[[") },
	} {
		tree, seed := failing(t, texts, fails)
		if got, _ := shrink(tree, fails); got.Value() != want {
			t.Errorf("seed %d shrinks to %s, want %s", seed, got.Value(), want)
		}
	}
}

func TestJSONPanicsOnANegativeDepth(t *testing.T) {
	for want, build := range map[string]func(){
		"gen.JSON: depth -1 is negative":      func() { gen.JSON(-1) },
		"gen.JSONValue: depth -1 is negative": func() { gen.JSONValue(-1) },
	} {
		if got := panics(build); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
	if s := gen.JSON(0).Draw(stream(1, 0), 0).Value(); strings.ContainsAny(s, "[{") && s[0] != '"' {
		t.Errorf("depth 0 draws %s", s)
	}
}
