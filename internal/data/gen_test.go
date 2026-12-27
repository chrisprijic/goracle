package data_test

import (
	"bytes"
	"errors"
	"fmt"
	html "html/template"
	"math"
	"slices"
	"testing"
	text "text/template"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

type badge struct {
	Rate  float64
	Name  string
	Bytes []byte
	Any   any
	Size  *int8
}

type crate struct {
	Badges []badge
	Named  map[string]*badge
	Flags  map[int8]bool
	Pair   [2]float32
	Any    any
	hidden int8 // not data unless it is zero
}

var (
	negative = math.Copysign(0, -1)
	floats   = []float64{0, negative, 1, 12, 1e21, 1e-7, -1, math.NaN(), math.Inf(1), math.Inf(-1)}
	texts    = []string{"", "a", "ab", "b", "é", "<", "\"", "\n", "\xff", "\xfe\x01", "NaN", "1"}
	anys     = []any{nil, true, 1, 12, int8(1), uint8(1), 1.0, 12.0, negative, math.NaN(), math.Inf(1), "1", "\xff", [1]int{1}, [1]int{12},
		[]int(nil), []int{}, []any{}, map[string]any{}, struct{}{}, badge{}, &badge{}, small(1), small(12)}
)

type small int

// crates draws crates that are data, of parts that are easy to mix up.
func crates() gen.Arbitrary[crate] {
	leaves := gen.Rules{gen.Integer[int8](-1, 1), gen.ConstantFrom(texts...), gen.ConstantFrom(floats...), gen.ConstantFrom(anys...),
		gen.ConstantFrom(0, float32(negative), float32(math.NaN())), gen.ConstantFrom([]byte(nil), []byte{}, []byte{1})}
	badges := gen.Derive[badge](leaves)
	return gen.Derive[crate](leaves, badges, gen.OneOf(gen.Constant([]badge(nil)), gen.Slice(badges, 0, 2)),
		gen.Override[crate]("hidden", gen.Constant[int8](0)))
}

// gen compares values by code of its own, so that it needs nothing from
// goracle. The runner compares them with Equal. The two must agree on data,
// or a fixed history could be refused, or judged as another one.
func TestGenComparesDataAsEqualDoes(t *testing.T) {
	crates := crates()
	pairs, equal := 0, 0
	compare := func(a, b any) {
		_, errA := data.Encode(a)
		_, errB := data.Encode(b)
		if errA != nil || errB != nil {
			return
		}
		pairs++
		want := data.Equal(a, b)
		if want {
			equal++
		}
		if _, err := gen.Constant(a).TakeBack(b); (err == nil) != want {
			t.Errorf("Equal says %v and gen says %v:\n%s\n%s", want, err, data.Display(a), data.Display(b))
		}
	}
	drawn := gen.SampleSeed(crates, 1, 150)
	for i, a := range drawn {
		if a.hidden != 0 {
			t.Fatal("drew a crate that is not data")
		}
		if copied, err := data.Clone(a); err == nil {
			compare(a, copied)
		}
		compare(a, drawn[(i+1)%len(drawn)])
		tree, err := crates.TakeBack(a)
		if err != nil {
			t.Fatal(err)
		}
		for child := range tree.Shrinks() {
			compare(a, child.Value())
		}
	}
	for _, a := range anys {
		for _, b := range anys {
			compare(a, b)
		}
	}
	if pairs < 4000 || equal < 150 {
		t.Fatalf("compared only %d pairs, %d of them equal", pairs, equal)
	}
}

// A map taken back shrinks in the order of its keys, and a printed path
// counts on that order. It is the order of the keys' encodings.
func TestGenOrdersKeysAsTheirEncodings(t *testing.T) {
	type point struct {
		X, Y int
		Name string
	}
	type sealed struct {
		N int
		_ int
	}
	type nested struct {
		At   sealed
		Rate float64
	}
	ordered(t, []int{-12, -1, 0, 1, 2, 10, 12, 100})
	ordered(t, []uint8{0, 1, 2, 10, 12, 100})
	ordered(t, []bool{true, false})
	ordered(t, texts)
	ordered(t, slices.DeleteFunc(slices.Clone(floats), func(f float64) bool { return math.IsNaN(f) || f == 0 }))
	ordered(t, []float64{math.NaN(), 1, negative})
	ordered(t, []float32{0.1, 1.5, 12, 1e21, 1e-7})
	ordered(t, [][2]int{{1, 2}, {1, 12}, {12, 1}, {2, 1}})
	ordered(t, []point{{1, 2, ""}, {1, 12, ""}, {12, 1, ""}, {1, 2, "a"}, {1, 2, "ab"}, {1, 2, "\xff"}})
	ordered(t, []sealed{{N: 1}, {N: 12}, {N: 2}, {N: -1}})
	ordered(t, []nested{{sealed{N: 1}, 1}, {sealed{N: 12}, 1}, {sealed{N: 1}, 12}, {sealed{N: 1}, math.Inf(1)}})
	ordered(t, []any{nil, true, false, 1, 12, int8(1), 1.0, 12.0, "1", "\xff", "NaN", math.NaN(), math.Inf(1), small(1), small(12), [1]int{1}, [1]int{12}, point{X: 1}, point{X: 12}})
	texts := map[string]bool{}
	pointers(t, slices.DeleteFunc(gen.SampleSeed(crates(), 2, 25), func(c crate) bool {
		text, err := data.Encode(c)
		seen := texts[string(text)]
		texts[string(text)] = true
		return err != nil || seen
	})...)
	pointers(t, 1, 12, 2)
	pointers(t, "", "a", "ab", "<", "\xff", "\xfe\x01")
	pointers(t, []byte{}, []byte{1}, []byte{1, 2}, []byte{208}, []byte{255, 255})
	pointers(t, [2]byte{1}, [2]byte{12}, [2]byte{208})
	pointers(t, []int{}, []int{1}, []int{12}, []int{1, 2})
	pointers(t, []string{}, []string{"a"}, []string{"a", "b"}, []string{"\xff"})
	pointers(t, map[string]int{}, map[string]int{"a": 1}, map[string]int{"a": 12}, map[string]int{"<": 1, "b": 2}, map[string]int{"=": 1}, map[string]int{"\xff": 1})
	pointers(t, map[int]int{}, map[int]int{1: 1}, map[int]int{12: 1}, map[int]int{2: 1, 12: 1}, map[int]int{-1: 1})
	pointers(t, map[bool]int{}, map[bool]int{true: 1}, map[bool]int{false: 1, true: 1}, map[bool]int{true: 12})
	pointers[error](t, errors.New("a"), errors.New("ab"), fmt.Errorf("a: %w", errors.New("b")), errors.Join(errors.New("a")))
	pointers[any](t, 1, 12, true, "a", "\xff", 1.5, []any{}, []any(nil), []any{1.0}, []any{"a", nil}, []int{1}, map[string]any{}, map[string]any(nil),
		map[string]any{"a": 1}, map[string]any{"$type": "a"}, map[string]any{"\xff": 1.0}, map[any]any{1: 2}, []byte{1}, []byte{208}, point{X: 1}, small(1))
	ordered(t, []any{(*html.Template)(nil), (*text.Template)(nil), (*[]html.Template)(nil), (*[]text.Template)(nil), (*[2]html.Template)(nil), (*[2]text.Template)(nil),
		(*map[int]html.Template)(nil), (*map[int]text.Template)(nil), [1]time.Month{1}, [1]small{1},
		(*map[small]point)(nil), (*struct{ A small })(nil), (*struct {
			A small `x:"y"`
		})(nil), (*struct{ small })(nil), (*struct{ small small })(nil), (*struct{ html.Template })(nil), (*struct{ text.Template })(nil), (*struct{})(nil), (*any)(nil), (*error)(nil), struct{}{}})
}

// pointers orders pointers to values, the only keys that hold a slice or a map.
func pointers[T any](t *testing.T, values ...T) {
	t.Helper()
	keys := []*T{nil}
	for i := range values {
		keys = append(keys, &values[i])
	}
	ordered(t, keys)
}

func ordered[K comparable](t *testing.T, keys []K) {
	t.Helper()
	maps := gen.MapOf(gen.ConstantFrom(keys...), gen.Constant(true), 1, 2)
	for i, a := range keys {
		for _, b := range keys[i+1:] {
			first, errA := data.EncodeTyped(a)
			second, errB := data.EncodeTyped(b)
			if errA != nil || errB != nil {
				t.Fatal(errA, errB)
			}
			tree, err := maps.TakeBack(map[K]bool{a: true, b: true})
			if err != nil {
				t.Fatalf("%T: %s and %s: %v", a, first, second, err)
			}
			// The first child drops the first key, so it holds the second.
			for child := range tree.Shrinks() {
				if len(child.Value()) != 1 {
					t.Fatalf("the first child holds %v", child.Value())
				}
				for k := range child.Value() {
					want := b
					if bytes.Compare(first, second) > 0 {
						want = a
					}
					if !data.Equal(k, want) {
						t.Errorf("%T: gen orders %s and %s another way", a, first, second)
					}
				}
				break
			}
		}
	}
}
