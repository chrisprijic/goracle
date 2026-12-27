package gen

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strconv"
)

// UniqueSlice draws non-nil slices of elem with a length in [min, max]
// whose elements have distinct keys, as fast-check's uniqueArray with a
// selector does. Keys compare with ==, as Go map keys do, so two NaN keys
// differ and -0 equals 0. For a comparable element, key may return the
// element itself.
//
// It draws a length as Slice does, then elements, dropping each whose key
// it already holds. Once the slice holds min elements, max dropped draws
// in a row end it short of that length, as in fast-check. Below min it
// keeps drawing, so a min as large as the number of keys elem can draw,
// such as 10 distinct values of Integer(0, 9), still draws. It panics after
// 100 times min dropped draws in a row: elem then has too few distinct
// keys for min, or draws some of them too rarely.
//
// It shrinks as Slice does and skips an element shrink whose key another
// element holds, so every shrink keeps the keys distinct. It takes back a
// slice of legal length with distinct keys whose elements elem takes back;
// nil only when min is 0, as nil. It panics when key is nil, or min is
// negative or above max.
func UniqueSlice[T any, K comparable](elem Arbitrary[T], key func(T) K, min, max int) Arbitrary[[]T] {
	panicIfUnfit(elem, "gen.UniqueSlice: elem")
	if key == nil {
		panic("gen.UniqueSlice: nil key")
	}
	lengths(min, max, "gen.UniqueSlice")
	fits := distinctBy(key)
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand, bias int) Tree[[]T] {
			return sliceTree(distinct(r, bias, elem.draw, key, min, max, "gen.UniqueSlice"), min, fits)
		},
		back: func(v []T) (Tree[[]T], error) {
			if err := misfit("gen.UniqueSlice", "length", len(v), min, max); err != nil {
				return Tree[[]T]{}, err
			}
			if v == nil {
				return leaf[[]T](nil), nil
			}
			elems := make([]Tree[T], len(v))
			at := make(map[K]int, len(v))
			for i, x := range v {
				t, err := elem.TakeBack(x)
				if err != nil {
					return Tree[[]T]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				// elem may take back another pointer to equal data.
				k := key(t.value)
				if j, ok := at[k]; ok {
					return Tree[[]T]{}, refuse("gen.UniqueSlice", "elements "+strconv.Itoa(j)+" and "+strconv.Itoa(i)+" have the same key")
				}
				elems[i], at[k] = t, i
			}
			return sliceTree(elems, min, fits), nil
		},
	}
}

// distinct draws a length as drawn does, then elements, dropping each whose
// key it already holds, as fast-check's generateNItemsNoDuplicates does.
// who names the caller in a panic.
func distinct[T any, K comparable](r *rand.Rand, bias int, draw func(*rand.Rand, int) Tree[T], key func(T) K, min, max int, who string) []Tree[T] {
	n, each := length(r, bias, min, max)
	elems := make([]Tree[T], 0, n)
	held := make(map[K]bool, n)
	for dropped := 0; len(elems) < n; {
		t := draw(r, each)
		if k := key(t.value); !held[k] {
			held[k] = true
			elems, dropped = append(elems, t), 0
			continue
		}
		dropped++
		switch {
		case len(elems) >= min && dropped >= max:
			return elems
		case len(elems) < min && dropped >= 100*min:
			panic(who + ": " + strconv.Itoa(dropped) + " draws in a row repeated a key while " + strconv.Itoa(len(elems)) +
				" of the minimum " + strconv.Itoa(min) + " were drawn, so the element has too few distinct keys")
		}
	}
	return elems
}

// distinctBy is sliceTree's fits for elements with distinct keys: an
// element may shrink to a value whose key no other element holds.
func distinctBy[T any, K comparable](key func(T) K) func([]Tree[T]) func(int, T) bool {
	return func(elems []Tree[T]) func(int, T) bool {
		at := make(map[K]int, len(elems))
		for i, e := range elems {
			at[key(e.value)] = i
		}
		return func(i int, v T) bool {
			j, ok := at[key(v)]
			return !ok || j == i
		}
	}
}

// MapOf draws non-nil maps from keys to values with a size in [min, max],
// as fast-check's dictionary and map do: a UniqueSlice of entries keyed by
// their keys, each drawing its key and then its value, made into a map.
// Like UniqueSlice, it panics when keys has too few distinct values for
// min. It draws and shrinks in the order of that slice, deleting entries
// and then shrinking each key and value in turn, never in Go's map order,
// so a seed and path name one map.
//
// It takes back a map when keys takes back each of its keys and values
// each of its values, and nil only when min is 0, as nil. It orders the
// entries by what their keys hold, so it refuses a map with two keys that
// hold the same, such as two NaN keys, and one with a key that holds a
// channel. A set is a map to empty structs:
//
//	gen.MapOf(gen.Integer(0, 99), gen.Constant(struct{}{}), 0, 10)
//
// It panics when min is negative or above max.
func MapOf[K comparable, V any](keys Arbitrary[K], values Arbitrary[V], min, max int) Arbitrary[map[K]V] {
	return mapOf(keys, values, min, max, writeTyped[K])
}

// mapOf is MapOf with what writes a key, which orders a map taken back.
func mapOf[K comparable, V any](keys Arbitrary[K], values Arbitrary[V], min, max int, text func(K) (*writer, error)) Arbitrary[map[K]V] {
	panicIfUnfit(keys, "gen.MapOf: keys")
	panicIfUnfit(values, "gen.MapOf: values")
	lengths(min, max, "gen.MapOf")
	key := func(e entry[K, V]) K { return e.key }
	fits := distinctBy(key)
	draw := func(r *rand.Rand, bias int) Tree[entry[K, V]] {
		k := keys.draw(r, bias)
		return entryTree(k, values.draw(r, bias))
	}
	return Arbitrary[map[K]V]{
		draw: func(r *rand.Rand, bias int) Tree[map[K]V] {
			return mapTree(sliceTree(distinct(r, bias, draw, key, min, max, "gen.MapOf"), min, fits), toMap[K, V])
		},
		back: func(m map[K]V) (Tree[map[K]V], error) {
			if err := misfit("gen.MapOf", "size", len(m), min, max); err != nil {
				return Tree[map[K]V]{}, err
			}
			if m == nil {
				return leaf[map[K]V](nil), nil
			}
			es, err := inKeyOrder(m, text)
			if err != nil {
				return Tree[map[K]V]{}, err
			}
			elems := make([]Tree[entry[K, V]], len(es))
			for i, e := range es {
				at := "[" + string(e.text) + "]"
				k, err := keys.TakeBack(e.key)
				if err != nil {
					return Tree[map[K]V]{}, within(err, at)
				}
				v, err := values.TakeBack(e.value)
				if err != nil {
					return Tree[map[K]V]{}, within(err, at)
				}
				elems[i] = entryTree(k, v)
			}
			return mapTree(sliceTree(elems, min, fits), toMap[K, V]), nil
		},
	}
}

// entry is one key of a map and its value.
type entry[K comparable, V any] struct {
	key   K
	value V
}

// entryTree is the tree of an entry: its key shrinks first, then its value.
func entryTree[K comparable, V any](k Tree[K], v Tree[V]) Tree[entry[K, V]] {
	return Tree[entry[K, V]]{value: entry[K, V]{k.value, v.value}, selves: joined(k.selves, v.selves), children: func(yield func(Tree[entry[K, V]]) bool) {
		for c := range k.Shrinks() {
			if !yield(entryTree(c, v)) {
				return
			}
		}
		for c := range v.Shrinks() {
			if !yield(entryTree(k, c)) {
				return
			}
		}
	}}
}

func toMap[K comparable, V any](es []entry[K, V]) map[K]V {
	m := make(map[K]V, len(es))
	for _, e := range es {
		m[e.key] = e.value
	}
	return m
}

// writtenEntry is an entry with the text of its key.
type writtenEntry[K comparable, V any] struct {
	entry[K, V]
	text []byte
}

// inKeyOrder returns the entries of m sorted by the text of their keys, which
// must differ.
func inKeyOrder[K comparable, V any](m map[K]V, text func(K) (*writer, error)) ([]writtenEntry[K, V], error) {
	es := make([]writtenEntry[K, V], 0, len(m))
	for k, v := range m {
		w, err := text(k)
		if err != nil {
			return nil, refuse("gen.MapOf", "a key "+err.Error()+", so the map has no fixed order")
		}
		es = append(es, writtenEntry[K, V]{entry[K, V]{k, v}, w.text})
	}
	slices.SortFunc(es, func(a, b writtenEntry[K, V]) int { return bytes.Compare(a.text, b.text) })
	for i := 1; i < len(es); i++ {
		if bytes.Equal(es[i-1].text, es[i].text) {
			return nil, refuse("gen.MapOf", "two keys encode as "+string(es[i].text)+", so the map has no fixed order")
		}
	}
	return es, nil
}
