package gen

import (
	"fmt"
	"reflect"
	"strconv"
	"unsafe"
)

// source is an Arbitrary of any type.
type source interface {
	drawn() reflect.Type
	valid() bool
	plain() bool
	share() int
	open(who string) Arbitrary[any]
}

func (a Arbitrary[T]) drawn() reflect.Type            { return reflect.TypeFor[T]() }
func (a Arbitrary[T]) valid() bool                    { return a.draw != nil }
func (a Arbitrary[T]) open(who string) Arbitrary[any] { return widen[any](a, who) }

// StructOf draws values of the struct T whose fields come from parts, one
// for each field in order, as in a composite literal without field names:
//
//	gen.StructOf[point](gen.Integer(0, 9), gen.Integer(0, 9))
//
// Each part must draw the type of its field or, when the field is an
// interface, a type that implements it. StructOf draws, shrinks and takes
// back as Struct does with a Field for every field.
//
// Go cannot check parts when it compiles, so StructOf panics when T is not a
// struct, when their number or a type is wrong, or when one is nil or the
// zero Arbitrary. Swapping two fields of one type in T goes unnoticed. For a
// large struct, or to leave fields zero, use Struct.
func StructOf[T any](parts ...source) Arbitrary[T] {
	const who = "gen.StructOf"
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("%s: %v is not a struct", who, t))
	}
	if t.NumField() != len(parts) {
		panic(fmt.Sprintf("%s: %v has %d fields, not %d", who, t, t.NumField(), len(parts)))
	}
	fields := make([]StructField[T], len(parts))
	for i, p := range parts {
		f := t.Field(i)
		if p == nil || !p.valid() {
			panic(who + ": part " + strconv.Itoa(i) + " is nil or the zero Arbitrary")
		}
		if !p.plain() {
			panic(who + ": part " + strconv.Itoa(i) + weighted)
		}
		if !assignable(f.Type, p.drawn()) {
			panic(fmt.Sprintf("%s: part %d draws %v, but %v.%s is %v", who, i, p.drawn(), t, f.Name, f.Type))
		}
		fields[i] = fieldAt[T](i, f, p.open(who))
	}
	return Struct(fields...)
}

// fieldAt binds the field f, number i of T, to a. Like Field, it writes
// through the field's address, because the field may be unexported.
func fieldAt[T any](i int, f reflect.StructField, a Arbitrary[any]) StructField[T] {
	at := func(v *T) reflect.Value {
		return reflect.NewAt(f.Type, unsafe.Add(unsafe.Pointer(v), f.Offset)).Elem()
	}
	return bind(part{[]int{i}, f.Name}, a,
		func(dst *T, v any) {
			if v != nil { // a nil interface leaves the field zero
				at(dst).Set(reflect.ValueOf(v))
			}
		},
		func(v *T) any { return at(v).Interface() })
}
