package gen

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"unicode/utf8"
)

// same reports whether a and b have one type and hold equal values. NaN is
// the same as NaN, -0 is not 0, nil is not empty, and pointers count by what
// they point at. Values that cannot be written compare with
// reflect.DeepEqual.
func same(a, b any) bool {
	x, errA := write(reflect.ValueOf(a))
	y, errB := write(reflect.ValueOf(b))
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	return reflect.TypeOf(a) == reflect.TypeOf(b) && bytes.Equal(x.text, y.text) && slices.Equal(x.types, y.types)
}

// isZero is v.IsZero, except that a struct or an array that holds -0 is not
// zero.
func isZero(v reflect.Value) bool {
	x, err := write(v)
	zero, _ := write(reflect.Zero(v.Type()))
	return err == nil && bytes.Equal(x.text, zero.text)
}

// errUnwritable is why a value has no text.
var errUnwritable = errors.New("holds a func, a channel or itself")

// writer writes a value as text that is the same for the same values. The
// text places a key in the shrinks of a map taken back and chooses what a
// drawn func returns, so a change to it changes what saved seeds and paths
// name. It runs no method of the value.
type writer struct {
	text  []byte
	types []reflect.Type // of what each interface holds, in order
	open  map[visit]bool // what the walk is inside of
}

type visit struct {
	at  uintptr
	typ reflect.Type
	n   int
}

func write(v reflect.Value) (*writer, error) {
	w := &writer{open: map[visit]bool{}}
	return w, w.value(v)
}

// writeTyped writes x as a T, so that it names the type of what a T that is
// an interface holds.
func writeTyped[T any](x T) (*writer, error) { return write(reflect.ValueOf(&x).Elem()) }

func (w *writer) value(v reflect.Value) error {
	switch v.Kind() {
	case reflect.Invalid:
		w.add("null")
	case reflect.Bool:
		w.text = strconv.AppendBool(w.text, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		w.text = strconv.AppendInt(w.text, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		w.text = strconv.AppendUint(w.text, v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		w.float(v.Float(), v.Type().Bits())
	case reflect.Complex64, reflect.Complex128:
		w.float(real(v.Complex()), v.Type().Bits()/2)
		w.add(",")
		w.float(imag(v.Complex()), v.Type().Bits()/2)
	case reflect.String:
		w.string(v.String())
	case reflect.Array:
		return w.list(v)
	case reflect.Struct:
		return w.fields(v)
	default:
		if v.IsNil() {
			w.add("null")
			return nil
		}
		return w.reference(v)
	}
	return nil
}

func (w *writer) add(s string) { w.text = append(w.text, s...) }

// reference writes what v, which is not nil, refers to.
func (w *writer) reference(v reflect.Value) error {
	var here visit
	switch v.Kind() {
	case reflect.Interface:
		return w.dynamic(v.Elem())
	case reflect.Slice, reflect.Map:
		here = visit{v.Pointer(), v.Type(), v.Len()}
		if here.n == 0 {
			w.add("[]")
			return nil
		}
	case reflect.Pointer:
		here = visit{v.Pointer(), v.Type(), 1}
	default:
		return errUnwritable
	}
	if w.open[here] {
		return errUnwritable
	}
	w.open[here] = true
	defer delete(w.open, here)
	switch v.Kind() {
	case reflect.Slice:
		return w.list(v)
	case reflect.Map:
		return w.entries(v)
	}
	start := len(w.text)
	err := w.value(v.Elem())
	if bytes.HasPrefix(w.text[start:], []byte("null")) {
		w.add("&") // to tell a pointer to nil from nil
	}
	return err
}

// dynamic writes what an interface holds. What JSON can hold as a bool, a
// number or a string stands for itself, and anything else has its type named.
func (w *writer) dynamic(v reflect.Value) error {
	t := v.Type()
	w.types = append(w.types, t)
	if t == reflect.TypeFor[bool]() || t == reflect.TypeFor[string]() && utf8.ValidString(v.String()) ||
		t == reflect.TypeFor[float64]() && !math.IsNaN(v.Float()) && !math.IsInf(v.Float(), 0) {
		return w.value(v)
	}
	name := t.String()
	if t.PkgPath() != "" {
		name = t.PkgPath() + "." + t.Name()
	}
	w.add(`{"$type":`)
	w.string(name)
	w.add(`,"$value":`)
	err := w.value(v)
	w.add("}")
	return err
}

func (w *writer) list(v reflect.Value) error {
	w.add("[")
	for i := range v.Len() {
		if i > 0 {
			w.add(",")
		}
		if err := w.value(v.Index(i)); err != nil {
			return err
		}
	}
	w.add("]")
	return nil
}

// fields writes the exported fields of v and then the others, so that keys
// sort by what their package shows of them first.
func (w *writer) fields(v reflect.Value) error {
	for _, exported := range []bool{true, false} {
		w.add("{")
		sep := ""
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() != exported {
				continue
			}
			w.add(sep)
			sep = ","
			if err := w.value(v.Field(i)); err != nil {
				return err
			}
		}
		w.add("}")
	}
	return nil
}

// entries writes a map in the order of the text of its entries.
func (w *writer) entries(v reflect.Value) error {
	all := make([]*writer, 0, v.Len())
	for k, x := range v.Seq2() {
		e := &writer{open: w.open}
		if err := e.value(k); err != nil {
			return err
		}
		e.add(":")
		if err := e.value(x); err != nil {
			return err
		}
		all = append(all, e)
	}
	slices.SortFunc(all, func(a, b *writer) int { return bytes.Compare(a.text, b.text) })
	w.add("{")
	for _, e := range all {
		w.add(string(e.text) + ",")
		w.types = append(w.types, e.types...)
	}
	w.add("}")
	return nil
}

// string writes valid UTF-8 as JSON and any other string as its bytes.
func (w *writer) string(s string) {
	if !utf8.ValidString(s) {
		w.list(reflect.ValueOf([]byte(s)))
		return
	}
	text, _ := json.Marshal(s)
	w.add(string(text))
}

func (w *writer) float(f float64, bits int) {
	switch {
	case math.IsNaN(f) || math.IsInf(f, 0):
		w.string(strconv.FormatFloat(f, 'g', -1, bits))
	case bits == 32:
		text, _ := json.Marshal(float32(f))
		w.add(string(text))
	default:
		text, _ := json.Marshal(f)
		w.add(string(text))
	}
}
