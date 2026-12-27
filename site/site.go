// Package site is the runtime for goracle gaps build overlays.
// Its functions are called by generated Go expressions. Each records its
// evaluation in the process's work meter and applies the process's
// mutation when it names the site.
package site

import (
	"cmp"
	"crypto/sha1"
	"fmt"
	"math"
	"reflect"

	"github.com/chrisprijic/goracle/internal/meter"
)

// Tick counts a function entry or loop pass. An opaque operation disqualifies
// this unit from deterministic work comparisons. Past the unit's work limit
// it panics, which cuts the unit.
func Tick(opaque bool) { meter.Tick(opaque) }

// Active records that site id was reached and reports whether it is the
// active mutant.
func Active(id string) bool { return meter.Hit(id, false, 0, nil) }

// Infect is Active for a mutant that changes a value wherever it is reached,
// so that reaching it records an infection.
func Infect(id string) bool { return meter.Hit(id, true, 0, nil) }

// Flip negates v when id is the active mutant. Reaching it infects.
func Flip[B ~bool](id string, v B) B {
	if meter.Hit(id, true, 0, nil) {
		return !v
	}
	return v
}

// Branch records an if's outcome, and forces it true when yes is the active
// mutant and false when no is.
func Branch[B ~bool](yes, no string, v B) B {
	branch := uint8(1)
	if v {
		branch = 2
	}
	force := meter.Hit(yes, !bool(v), branch, nil)
	if meter.Hit(no, bool(v), branch, nil) {
		return false
	}
	if force {
		return true
	}
	return v
}

// Order compares once in the original type. Ties distinguish the two operators.
func Order[T cmp.Ordered](id, op string, x, y T) bool {
	swapped := meter.Hit(id, x == y, 0, func() string { return scalar(x) + ", " + scalar(y) })
	switch op {
	case "<":
		if swapped {
			return x <= y
		}
		return x < y
	case "<=":
		if swapped {
			return x < y
		}
		return x <= y
	case ">":
		if swapped {
			return x >= y
		}
		return x > y
	default:
		if swapped {
			return x > y
		}
		return x >= y
	}
}

// scalar avoids invoking String or Format methods on production values. A
// string past 40 characters shows its first 37 and a digest of the whole,
// so two different strings never show alike, and the cut never splits a
// character (capture-setup.mjs lines 732 to 749).
func scalar(x any) string {
	v := reflect.ValueOf(x)
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if r := []rune(s); len(r) > 40 {
			sum := sha1.Sum([]byte(s))
			return fmt.Sprintf("%q#%x", string(r[:37])+"...", sum[:4])
		}
		return fmt.Sprintf("%q", s)
	case reflect.Float32, reflect.Float64:
		return fmt.Sprint(v.Float())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprint(v.Int())
	default:
		return fmt.Sprint(v.Uint())
	}
}

// Logic evaluates x && y or x || y, swapped when id is the active mutant.
func Logic[B ~bool](id string, and bool, x B, y func() B) B {
	if Active(id) {
		and = !and
	}
	if and {
		return x && y()
	}
	return x || y()
}

// Value evaluates eval, or gives the zero value when id is the active mutant.
func Value[T any](id string, eval func() T) (z T) {
	if Active(id) {
		return z
	}
	return eval()
}

// Return gives v, or the zero value when id is the active mutant.
func Return[T any](id string, v T) (z T) {
	if Active(id) {
		return z
	}
	return v
}

type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr | ~float32 | ~float64 | ~complex64 | ~complex128
}

// Arithmetic computes x + y or x - y, swapped when id is the active mutant.
// It infects where the swap changes the value.
func Arithmetic[T number](id string, add bool, x, y T) T {
	if meter.Hit(id, !identical(x+y, x-y), 0, nil) {
		add = !add
	}
	if add {
		return x + y
	}
	return x - y
}

// identical reports whether x and y are the same value. Zero and negative
// zero compare equal and are not.
func identical[T number](x, y T) bool {
	if x != y {
		return false
	}
	v, w := reflect.ValueOf(x), reflect.ValueOf(y)
	switch {
	case v.CanFloat():
		return math.Signbit(v.Float()) == math.Signbit(w.Float())
	case v.CanComplex():
		a, b := v.Complex(), w.Complex()
		return math.Signbit(real(a)) == math.Signbit(real(b)) && math.Signbit(imag(a)) == math.Signbit(imag(b))
	}
	return true
}

// Step increments or decrements *p, the other way when id is the active
// mutant. Reaching it infects.
func Step[T number](id string, increase bool, p *T) {
	if Infect(id) {
		increase = !increase
	}
	if increase {
		(*p)++
	} else {
		(*p)--
	}
}
