package gen

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"unsafe"

	"github.com/chrisprijic/goracle/internal/data"
)

// StructField is one field of a Struct, built by Field.
type StructField[T any] struct {
	part
	draw func(*rand.Rand, int) fieldTree[T]
	back func(*T) (fieldTree[T], error)
}

// fieldTree is one field's drawn tree: it sets the field, and its children
// keep their own children, so a nested shrink continues at later depths.
type fieldTree[T any] struct {
	set      func(*T)
	children iter.Seq[fieldTree[T]]
	selves   iter.Seq[self]
}

// Field binds the field of T that get points into to the arbitrary a:
//
//	gen.Field(func(q *query) *int { return &q.Key }, gen.Integer(0, 9))
//
// get must return a pointer to a field of its argument, or to an element of
// an array in it, without following a pointer. Field calls it once, on a
// zero T, and every later read and write uses the field it found, so get
// cannot choose a field by the value. Field panics when get points
// anywhere else, and when several zero-sized fields of one type share the
// address it returns.
func Field[T, F any](get func(*T) *F, a Arbitrary[F]) StructField[T] {
	panicIfUnfit(a, "gen.Field: a")
	if get == nil {
		panic("gen.Field: nil get")
	}
	p, at := place(get)
	return bind(p, a, func(dst *T, v F) { *at(dst) = v }, func(v *T) F { return *at(v) })
}

// bind is the field at p, which set writes and get reads, drawn from a.
func bind[T, F any](p part, a Arbitrary[F], set func(*T, F), get func(*T) F) StructField[T] {
	var conv func(Tree[F]) fieldTree[T]
	conv = func(t Tree[F]) fieldTree[T] {
		return fieldTree[T]{
			set:    func(dst *T) { set(dst, t.value) },
			selves: t.selves,
			children: func(yield func(fieldTree[T]) bool) {
				for c := range t.Shrinks() {
					if !yield(conv(c)) {
						return
					}
				}
			},
		}
	}
	return StructField[T]{
		part: p,
		draw: func(r *rand.Rand, bias int) fieldTree[T] { return conv(a.draw(r, bias)) },
		back: func(v *T) (fieldTree[T], error) {
			t, err := a.TakeBack(get(v))
			if err != nil {
				return fieldTree[T]{}, within(err, p.name)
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
		var in []iter.Seq[self]
		for _, f := range fs {
			f.set(&v)
			if f.selves != nil {
				in = append(in, f.selves)
			}
		}
		return Tree[T]{value: v, selves: joined(in...), children: func(yield func(Tree[T]) bool) {
			for i := range fs {
				for c := range fs[i].children {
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
		draw: func(r *rand.Rand, bias int) Tree[T] {
			fs := make([]fieldTree[T], len(fields))
			for i, f := range fields {
				fs[i] = f.draw(r, bias)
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
				if !data.IsZero(follow(rv, p.index)) {
					return Tree[T]{}, within(refuse("gen.Struct", "no Field binds it and it is not zero"), p.name)
				}
			}
			return node(fs), nil
		},
	}
}

// place finds the field of a zero T that get points into, and returns it
// with the function that reaches the same field of any T. Pointer
// arithmetic reaches it because the field is at a fixed offset and may be
// unexported, which reflection cannot set.
func place[T, F any](get func(*T) *F) (part, func(*T) *F) {
	const outside = "gen.Field: get must return a pointer to a field or array element of its argument"
	base := new(T)
	at := func() (at *F) {
		// get may follow a nil pointer of the zero T.
		defer func() { recover() }()
		return get(base)
	}()
	start, p := uintptr(unsafe.Pointer(base)), uintptr(unsafe.Pointer(at))
	t, f := reflect.TypeFor[T](), reflect.TypeFor[F]()
	if at == nil || p < start || p+f.Size() > start+t.Size() {
		panic(outside)
	}
	off := p - start
	found := locate(t, f, off, part{}, nil)
	switch {
	case len(found) == 0:
		panic(outside)
	case len(found) > 1:
		panic("gen.Field: " + found[0].name + " and " + found[1].name + " are zero-sized fields of one type at one address, so get cannot tell them apart")
	}
	return found[0], func(v *T) *F { return (*F)(unsafe.Add(unsafe.Pointer(v), off)) }
}

// locate appends to found the places inside at, of type t, that hold a
// value of type f at offset off, through struct fields and array elements.
// Only zero-sized values can share an offset, and two places are enough to
// show that, so it stops at two and reads at most two elements of an array
// of them.
func locate(t, f reflect.Type, off uintptr, at part, found []part) []part {
	if len(found) == 2 {
		return found
	}
	if t == f {
		return append(found, at)
	}
	switch t.Kind() {
	case reflect.Struct:
		for i := range t.NumField() {
			sf := t.Field(i)
			if holds(sf.Offset, sf.Type.Size(), off, f.Size()) {
				found = locate(sf.Type, f, off-sf.Offset, part{append(slices.Clone(at.index), i), join(at.name, sf.Name)}, found)
			}
		}
	case reflect.Array:
		first, end, size := 0, min(t.Len(), 2), t.Elem().Size()
		if size > 0 {
			first = int(off / size)
			end = min(first+1, t.Len())
		}
		for i := first; i < end; i++ {
			if o := uintptr(i) * size; holds(o, size, off, f.Size()) {
				found = locate(t.Elem(), f, off-o, part{append(slices.Clone(at.index), i), at.name + "[" + strconv.Itoa(i) + "]"}, found)
			}
		}
	}
	return found
}

// holds reports whether size bytes at offset o can contain n bytes at
// offset off. A zero-sized value at the end of another is outside it.
func holds(o, size, off, n uintptr) bool {
	return o <= off && off+n <= o+size && (off < o+size || size == 0)
}

// part is a place inside T: the steps to it, field or element numbers, and
// its name in Go syntax, such as Inner.Pair[1].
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
