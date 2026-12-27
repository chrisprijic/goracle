package gen

import (
	"fmt"
	"math/rand/v2"
	"reflect"
)

// fits reports whether a T can hold every F: they are one type, or T is an
// interface that F implements.
func fits[T, F any]() bool { return assignable(reflect.TypeFor[T](), reflect.TypeFor[F]()) }

func assignable(to, from reflect.Type) bool {
	return to == from || to.Kind() == reflect.Interface && from.Implements(to)
}

// isA reports whether v is an F, or a nil that the interface F can hold.
func isA[F any](v any) bool {
	if v == nil {
		return reflect.TypeFor[F]().Kind() == reflect.Interface
	}
	_, ok := v.(F)
	return ok
}

// typeOf names the type v holds, for a message.
func typeOf(v any) string {
	if v == nil {
		return "nil"
	}
	return reflect.TypeOf(v).String()
}

// widen draws the values of a, each of which a T can hold, as Ts. who names
// the caller in a take-back error.
func widen[T, F any](a Arbitrary[F], who string) Arbitrary[T] {
	if same, ok := any(a).(Arbitrary[T]); ok {
		return same
	}
	// A nil interface asserts to nothing, and the zero T or F is that nil.
	to := func(v F) T { t, _ := any(v).(T); return t }
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] { return mapTree(a.draw(r, bias), to) },
		back: func(v T) (Tree[T], error) {
			if !isA[F](v) {
				return Tree[T]{}, refuse(who, fmt.Sprintf("the value is %s, not %v", typeOf(v), reflect.TypeFor[F]()))
			}
			f, _ := any(v).(F)
			t, err := a.TakeBack(f)
			if err != nil {
				return Tree[T]{}, err
			}
			return mapTree(t, to), nil
		},
	}
}
