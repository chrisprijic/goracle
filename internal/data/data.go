// Package data copies, compares, encodes, and displays the values that
// oracle histories and observations hold.
//
// One canonical JSON encoding defines the data domain. A value is data when
// Encode accepts it, and two values of one type are equal when their
// encodings are the same bytes. Ordinary values encode exactly as
// encoding/json encodes them. NaN, infinities, invalid UTF-8, maps that JSON
// objects cannot key, and interface values whose dynamic type JSON loses use
// the extra forms that docs/data.md describes.
//
// No function here calls a method of the value it reads, so MarshalJSON,
// String, Error, and IsZero methods never run.
package data

import (
	"bytes"
	"reflect"
	"unicode/utf8"
)

// Error reports a value outside the data domain, or bytes that Decode
// rejects. Path locates the part in Go syntax, such as Ops[2].Amount, and is
// empty for the value itself.
type Error struct {
	Path   string
	Reason string
}

func (e *Error) Error() string {
	if e.Path == "" {
		return e.Reason
	}
	return e.Path + ": " + e.Reason
}

func fail(reason string) error { return &Error{Reason: reason} }

// within prefixes the path of a data error with seg, a field name or an
// index in brackets.
func within(err error, seg string) error {
	e, ok := err.(*Error)
	if !ok {
		return err
	}
	switch {
	case e.Path == "":
		e.Path = seg
	case e.Path[0] == '[':
		e.Path = seg + e.Path
	default:
		e.Path = seg + "." + e.Path
	}
	return err
}

// Clone returns a deep copy of v. Pointers and maps that v shares stay shared
// in the copy. Error values held in interfaces are shared, not copied: Go
// errors are immutable by convention, and sharing keeps errors.Is and
// errors.As working against sentinels.
func Clone[T any](v T) (T, error) {
	src := reflect.ValueOf(&v).Elem()
	if _, err := encode(src); err != nil {
		var zero T
		return zero, err
	}
	out := reflect.New(src.Type())
	c := cloner{seen: make(map[ref]reflect.Value)}
	c.copyValidated(out.Elem(), src)
	return *out.Interface().(*T), nil
}

// Equal reports whether a and b have the same dynamic type and the same
// data. NaN equals NaN, -0 differs from 0, and map order and pointer sharing
// do not count. Values outside the domain compare with reflect.DeepEqual.
func Equal(a, b any) bool {
	if reflect.TypeOf(a) != reflect.TypeOf(b) {
		return false
	}
	x, errA := Encode(a)
	y, errB := Encode(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	return bytes.Equal(x, y)
}

// Encode returns the canonical encoding of v under its dynamic type. To keep
// an interface type such as error or a history interface, pass a pointer:
// Encode(&v) encodes what v holds along with its type.
func Encode(v any) ([]byte, error) {
	return encode(reflect.ValueOf(v))
}

// Decode replaces the value that dst points to with the value that b
// encodes. It accepts what Encode produces and the output of json.Marshal
// for ordinary data. Unknown fields, trailing bytes, and type names this
// process cannot build are errors.
func Decode(b []byte, dst any) error {
	return decodeInto(b, dst)
}

// displayLimit caps Display's output, in bytes.
const displayLimit = 2000

// Display renders v for a report. It returns the encoding of data, and a
// description of the problem for anything else. It never panics.
func Display(v any) string {
	b, err := Encode(v)
	if err != nil {
		return "<" + typeName(reflect.TypeOf(v)) + ": " + err.Error() + ">"
	}
	if len(b) <= displayLimit {
		return string(b)
	}
	cut := displayLimit
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return string(b[:cut]) + "…"
}

// ref identifies a pointer, map, or slice while it is being read: its
// address, its type, and for a slice its length.
type ref struct {
	at  uintptr
	typ reflect.Type
	n   int
}

// cloner copies values that encode has already accepted, so it needs no
// checks of its own.
type cloner struct {
	seen map[ref]reflect.Value
}

func (c *cloner) copyValidated(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		r := ref{src.Pointer(), src.Type(), 0}
		if p, ok := c.seen[r]; ok {
			dst.Set(p)
			return
		}
		p := reflect.New(src.Type().Elem())
		c.seen[r] = p
		c.copyValidated(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Map:
		if src.IsNil() {
			return
		}
		r := ref{src.Pointer(), src.Type(), 0}
		if m, ok := c.seen[r]; ok {
			dst.Set(m)
			return
		}
		m := reflect.MakeMapWithSize(src.Type(), src.Len())
		c.seen[r] = m
		for it := src.MapRange(); it.Next(); {
			k := reflect.New(src.Type().Key()).Elem()
			v := reflect.New(src.Type().Elem()).Elem()
			c.copyValidated(k, it.Key())
			c.copyValidated(v, it.Value())
			m.SetMapIndex(k, v)
		}
		dst.Set(m)
	case reflect.Interface:
		if src.IsNil() {
			return
		}
		inner := src.Elem()
		if inner.Type().Implements(errorType) {
			dst.Set(src)
			return
		}
		v := reflect.New(inner.Type()).Elem()
		c.copyValidated(v, inner)
		dst.Set(v)
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		s := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		if src.Type().Elem().Kind() == reflect.Uint8 {
			reflect.Copy(s, src)
		} else {
			for i := range src.Len() {
				c.copyValidated(s.Index(i), src.Index(i))
			}
		}
		dst.Set(s)
	case reflect.Array:
		for i := range src.Len() {
			c.copyValidated(dst.Index(i), src.Index(i))
		}
	case reflect.Struct:
		for i := range src.NumField() {
			f := src.Type().Field(i)
			if f.IsExported() || f.Anonymous && f.Type.Kind() == reflect.Struct {
				c.copyValidated(dst.Field(i), src.Field(i))
			}
		}
	default:
		dst.Set(src)
	}
}
