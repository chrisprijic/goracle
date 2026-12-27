package gen

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// same reports whether a and b have one type and hold equal values. NaN is
// the same as NaN, -0 is not 0, nil is not empty, and pointers count by what
// they point at. Values that cannot be written compare with
// reflect.DeepEqual, and a value that is too deep is the same as nothing,
// itself included.
func same(a, b any) bool {
	x, errA := write(reflect.ValueOf(a))
	y, errB := write(reflect.ValueOf(b))
	if errA == errDeep || errB == errDeep {
		return false
	}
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

// deepest bounds nesting, since Go cannot recover from a full stack. It is
// well past the depth at which goracle itself refuses a history.
const deepest = 50_000

// Why a value has no text.
var (
	errUnwritable = errors.New("holds a func, a channel or itself")
	errDeep       = errors.New("is nested deeper than " + strconv.Itoa(deepest) + " levels")
)

// writer writes a value as text that is the same for the same values. The
// text places a key in the shrinks of a map taken back and chooses what a
// drawn func returns, so a change to it changes what saved seeds and paths
// name. It runs no method of the value.
type writer struct {
	text  []byte
	types []reflect.Type // of what each interface holds, in order
	*walk
}

// walk is where a writer is in a value. The writers of a map's entries share
// the one of the map.
type walk struct {
	open  map[visit]bool // what the walk is inside of
	depth int
	err   error // the walk goes on after errUnwritable, to notice errDeep
}

type visit struct {
	at  uintptr
	typ reflect.Type
	n   int
}

func write(v reflect.Value) (*writer, error) {
	w := &writer{walk: &walk{open: map[visit]bool{}}}
	w.value(v)
	return w, w.err
}

// writeTyped writes x as a T, so that it names the type of what a T that is
// an interface holds.
func writeTyped[T any](x T) (*writer, error) { return write(reflect.ValueOf(&x).Elem()) }

func (w *writer) value(v reflect.Value) {
	if w.depth == deepest {
		w.err = errDeep
	}
	if w.err == errDeep {
		return
	}
	w.depth++
	defer func() { w.depth-- }()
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
		w.list(v)
	case reflect.Struct:
		w.fields(v)
	default:
		if v.IsNil() {
			w.add("null")
			return
		}
		w.reference(v)
	}
}

func (w *writer) add(s string) { w.text = append(w.text, s...) }

// reference writes what v, which is not nil, refers to.
func (w *writer) reference(v reflect.Value) {
	var here visit
	switch v.Kind() {
	case reflect.Interface:
		w.dynamic(v.Elem())
		return
	case reflect.Slice, reflect.Map:
		here = visit{v.Pointer(), v.Type(), v.Len()}
	case reflect.Pointer:
		here = visit{v.Pointer(), v.Type(), 1}
	}
	if here.typ == nil || w.open[here] {
		w.err = errUnwritable
		return
	}
	w.open[here] = true
	defer delete(w.open, here)
	switch v.Kind() {
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			w.add(`"` + base64.StdEncoding.EncodeToString(v.Bytes()) + `"`)
			return
		}
		w.list(v)
	case reflect.Map:
		w.entries(v)
	case reflect.Pointer:
		start := len(w.text)
		w.value(v.Elem())
		if bytes.HasPrefix(w.text[start:], []byte("null")) {
			w.add("&") // to tell a pointer to nil from nil
		}
	}
}

// dynamic writes what an interface holds, and names its type unless it is one
// that encoding/json decodes into an any.
func (w *writer) dynamic(v reflect.Value) {
	t := v.Type()
	w.types = append(w.types, t)
	if fromJSON(v) {
		w.value(v)
		return
	}
	w.add(`{"$type":`)
	w.string(typeName(t))
	w.add(`,"$value":`)
	w.value(v)
	w.add("}")
}

func fromJSON(v reflect.Value) bool {
	switch v.Type() {
	case reflect.TypeFor[bool]():
		return true
	case reflect.TypeFor[string]():
		return utf8.ValidString(v.String())
	case reflect.TypeFor[float64]():
		return !math.IsNaN(v.Float()) && !math.IsInf(v.Float(), 0)
	case reflect.TypeFor[[]any]():
		return !v.IsNil()
	case reflect.TypeFor[map[string]any]():
		return !v.IsNil() && hasNames(v) && !v.MapIndex(reflect.ValueOf("$type")).IsValid()
	}
	return false
}

func (w *writer) list(v reflect.Value) {
	w.add("[")
	for i := range v.Len() {
		if i > 0 {
			w.add(",")
		}
		w.value(v.Index(i))
	}
	w.add("]")
}

// fields writes the exported fields of v and then the others, so that keys
// sort by what their package shows of them first.
func (w *writer) fields(v reflect.Value) {
	for _, exported := range []bool{true, false} {
		w.add("{")
		sep := ""
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() != exported {
				continue
			}
			w.add(sep)
			sep = ","
			w.value(v.Field(i))
		}
		w.add("}")
	}
}

// entries writes a map in the order of its keys: as a JSON object when JSON
// could, and otherwise as pairs. Pairs whose keys have one text sort by their
// values, and then by the identity of the types they hold, which is the same
// all through a process.
func (w *writer) entries(v reflect.Value) {
	object := hasNames(v)
	type pair struct {
		order string
		*writer
	}
	pairs := make([]pair, 0, v.Len())
	for k, x := range v.Seq2() {
		p := pair{writer: &writer{walk: w.walk}}
		if object {
			p.order = k.String()
			if k.Kind() != reflect.String {
				digits, _ := write(k)
				p.order = string(digits.text)
			}
			p.string(p.order)
			p.add(":")
		} else {
			p.add("[")
			p.value(k)
			p.order = string(p.text)
			p.add(",")
		}
		p.value(x)
		if !object {
			p.add("]")
		}
		pairs = append(pairs, p)
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		return cmp.Or(cmp.Compare(a.order, b.order), bytes.Compare(a.text, b.text), slices.CompareFunc(a.types, b.types, byIdentity))
	})
	start, end := "[", "]"
	if object {
		start, end = "{", "}"
	}
	w.add(start)
	for i, p := range pairs {
		if i > 0 {
			w.add(",")
		}
		w.text, w.types = append(w.text, p.text...), append(w.types, p.types...)
	}
	w.add(end)
}

func byIdentity(a, b reflect.Type) int {
	return cmp.Compare(reflect.ValueOf(a).Pointer(), reflect.ValueOf(b).Pointer())
}

// hasNames reports whether the keys of a map can name the members of a JSON
// object: integers, and strings that are valid UTF-8.
func hasNames(v reflect.Value) bool {
	switch v.Type().Key().Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	case reflect.String:
		for k := range v.Seq() {
			if !utf8.ValidString(k.String()) {
				return false
			}
		}
		return true
	}
	return false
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

// typeName is t.String() with the whole path of each package, so that the
// Template of html/template is not the one of text/template.
func typeName(t reflect.Type) string {
	if t.Name() != "" {
		if t.PkgPath() == "" {
			return t.Name()
		}
		return t.PkgPath() + "." + t.Name()
	}
	switch t.Kind() {
	case reflect.Pointer:
		return "*" + typeName(t.Elem())
	case reflect.Slice:
		return "[]" + typeName(t.Elem())
	case reflect.Array:
		return "[" + strconv.Itoa(t.Len()) + "]" + typeName(t.Elem())
	case reflect.Map:
		return "map[" + typeName(t.Key()) + "]" + typeName(t.Elem())
	case reflect.Struct:
		var fields []string
		for i := range t.NumField() {
			f := t.Field(i)
			field := f.Name + " " + typeName(f.Type)
			if f.Anonymous {
				field = f.Name + " = " + typeName(f.Type)
			}
			if f.PkgPath != "" {
				field = f.PkgPath + "." + field
			}
			if f.Tag != "" {
				field += " " + strconv.Quote(string(f.Tag))
			}
			fields = append(fields, field)
		}
		if fields != nil {
			return "struct { " + strings.Join(fields, "; ") + " }"
		}
	}
	return t.String()
}
