package gen

import (
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
)

// StructField is one field of a Struct, built by Field.
type StructField[T any] struct {
	index []int  // the steps from T to the field: field or element numbers
	name  string // the field in Go syntax, such as Lines or Inner.Pair[1]
	draw  func(*rand.Rand) fieldTree[T]
	back  func(*T) (fieldTree[T], error)
}

// fieldTree is one field's drawn tree: it sets the field, and its children
// keep their own children, so a nested shrink continues at later depths.
type fieldTree[T any] struct {
	set  func(*T)
	kids iter.Seq[fieldTree[T]]
}

// Field binds the field of T that get points into to the arbitrary a:
//
//	gen.Field(func(q *query) *int { return &q.Key }, gen.Integer(0, 9))
//
// get must return a pointer to a field of its argument, or to an element of
// an array in it, without following a pointer, and do nothing else; Field
// panics otherwise.
func Field[T, F any](get func(*T) *F, a Arbitrary[F]) StructField[T] {
	must(a, "gen.Field: a")
	if get == nil {
		panic("gen.Field: nil get")
	}
	index, name, ok := place(get)
	if !ok {
		panic("gen.Field: get must return a pointer to a field or array element of its argument")
	}
	var conv func(Tree[F]) fieldTree[T]
	conv = func(t Tree[F]) fieldTree[T] {
		return fieldTree[T]{
			set: func(dst *T) { *get(dst) = t.value },
			kids: func(yield func(fieldTree[T]) bool) {
				for c := range t.Shrinks() {
					if !yield(conv(c)) {
						return
					}
				}
			},
		}
	}
	return StructField[T]{
		index: index,
		name:  name,
		draw:  func(r *rand.Rand) fieldTree[T] { return conv(a.Draw(r)) },
		back: func(v *T) (fieldTree[T], error) {
			t, err := a.TakeBack(*get(v))
			if err != nil {
				return fieldTree[T]{}, within(err, name)
			}
			return conv(t), nil
		},
	}
}

// Struct draws values of T whose bound fields come from their arbitraries
// and whose other fields are zero. It shrinks one field at a time, in field
// order. It takes back a value whose bound fields their arbitraries take
// back and whose other fields are zero. It panics when two fields overlap
// or a field is the zero StructField.
func Struct[T any](fields ...StructField[T]) Arbitrary[T] {
	fields = slices.Clone(fields)
	bound := make([][]int, len(fields))
	for i, f := range fields {
		if f.draw == nil {
			panic("gen.Struct: field " + strconv.Itoa(i) + " is the zero StructField")
		}
		for _, g := range fields[:i] {
			if enters(f.index, g.index) || enters(g.index, f.index) {
				panic(fmt.Sprintf("gen.Struct: fields %q and %q overlap", g.name, f.name))
			}
		}
		bound[i] = f.index
	}
	free := unbound(reflect.TypeFor[T](), bound, nil, "")
	var node func([]fieldTree[T]) Tree[T]
	node = func(fs []fieldTree[T]) Tree[T] {
		var v T
		for _, f := range fs {
			f.set(&v)
		}
		return Tree[T]{value: v, kids: func(yield func(Tree[T]) bool) {
			for i := range fs {
				for c := range fs[i].kids {
					next := slices.Clone(fs)
					next[i] = c
					if !yield(node(next)) {
						return
					}
				}
			}
		}}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand) Tree[T] {
			fs := make([]fieldTree[T], len(fields))
			for i, f := range fields {
				fs[i] = f.draw(r)
			}
			return node(fs)
		},
		back: func(v T) (Tree[T], error) {
			fs := make([]fieldTree[T], len(fields))
			for i, f := range fields {
				t, err := f.back(&v)
				if err != nil {
					return Tree[T]{}, err
				}
				fs[i] = t
			}
			rv := reflect.ValueOf(&v).Elem()
			for _, p := range free {
				if !zero(follow(rv, p.index)) {
					return Tree[T]{}, within(refuse("gen.Struct", "no Field binds it and it is not zero"), p.name)
				}
			}
			return node(fs), nil
		},
	}
}

// place finds where get points inside a T, as the steps to that place and
// its name in Go syntax. It reports false when get points anywhere else or
// panics, as it does when it follows a nil pointer of the zero T.
func place[T, F any](get func(*T) *F) (index []int, name string, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	base := new(T)
	at := get(base)
	if at == nil {
		return nil, "", false
	}
	start, p := reflect.ValueOf(base).Pointer(), reflect.ValueOf(at).Pointer()
	t, f := reflect.TypeFor[T](), reflect.TypeFor[F]()
	if p < start || p+f.Size() > start+t.Size() {
		return nil, "", false
	}
	return locate(t, f, p-start)
}

// locate descends from t through struct fields and array elements to the
// value of type f at offset off.
func locate(t, f reflect.Type, off uintptr) (index []int, name string, ok bool) {
	for t != f || off != 0 {
		switch t.Kind() {
		case reflect.Struct:
			i := -1
			for j := range t.NumField() {
				if sf := t.Field(j); sf.Offset <= off && off+f.Size() <= sf.Offset+sf.Type.Size() {
					i = j
					break
				}
			}
			if i < 0 {
				return nil, "", false
			}
			sf := t.Field(i)
			index, name, t, off = append(index, i), join(name, sf.Name), sf.Type, off-sf.Offset
		case reflect.Array:
			i := 0
			if size := t.Elem().Size(); size > 0 {
				i = int(off / size)
				off -= uintptr(i) * size
			}
			if i >= t.Len() {
				return nil, "", false
			}
			index, name, t = append(index, i), name+"["+strconv.Itoa(i)+"]", t.Elem()
		default:
			return nil, "", false
		}
	}
	return index, name, true
}

// part is a piece of T that no Field binds.
type part struct {
	index []int
	name  string
}

// unbound lists the largest parts of t, at the steps at, that no bound
// field covers or enters.
func unbound(t reflect.Type, bound [][]int, at []int, name string) []part {
	inside := false
	for _, b := range bound {
		if enters(b, at) {
			return nil
		}
		inside = inside || enters(at, b)
	}
	if !inside {
		return []part{{at, name}}
	}
	var out []part
	switch t.Kind() {
	case reflect.Struct:
		for i := range t.NumField() {
			out = append(out, unbound(t.Field(i).Type, bound, append(slices.Clone(at), i), join(name, t.Field(i).Name))...)
		}
	case reflect.Array:
		for i := range t.Len() {
			out = append(out, unbound(t.Elem(), bound, append(slices.Clone(at), i), name+"["+strconv.Itoa(i)+"]")...)
		}
	}
	return out
}

// enters reports whether the steps outer lead to inner or above it.
func enters(outer, inner []int) bool {
	return len(outer) <= len(inner) && slices.Equal(outer, inner[:len(outer)])
}

func join(name, field string) string {
	if name == "" {
		return field
	}
	return name + "." + field
}

// zero is reflect's IsZero, except that -0 is not zero, because it is
// different data.
func zero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		return math.Float64bits(v.Float()) == 0
	case reflect.Array:
		for i := range v.Len() {
			if !zero(v.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range v.NumField() {
			if !zero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return v.IsZero()
}

// follow takes the steps index from v through fields and elements.
func follow(v reflect.Value, index []int) reflect.Value {
	for _, i := range index {
		if v.Kind() == reflect.Struct {
			v = v.Field(i)
		} else {
			v = v.Index(i)
		}
	}
	return v
}
