package data

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Inspect renders any value for a report, mainly one that is not data, in
// Go's composite literal syntax with full package paths, such as
// &example.com/quota.Order{Lines: []int{1, 2}, notify: <func func(int)>}.
// It reads the value by reflection alone and calls none of its methods, so
// a String, Error, GoString or Format method that panics cannot stop a
// report. A pointer, map or slice met again inside itself prints as
// <cycle>, and funcs and channels print as <func T> and <chan T>. Map
// entries are sorted by their keys' text. The result is at most 2000
// bytes, an ellipsis included.
func Inspect(v any) string {
	in := inspector{open: make(map[ref]bool)}
	in.value(reflect.ValueOf(v))
	return capped(in.buf)
}

// inspector writes a value until its text passes displayLimit, so the walk
// of a large or heavily shared value stops early.
type inspector struct {
	buf  []byte
	open map[ref]bool
}

func (in *inspector) value(v reflect.Value) {
	if len(in.buf) > displayLimit {
		return
	}
	if !v.IsValid() {
		in.buf = append(in.buf, "nil"...)
		return
	}
	t := v.Type()
	switch v.Kind() {
	case reflect.Bool:
		in.buf = strconv.AppendBool(in.buf, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		in.buf = strconv.AppendInt(in.buf, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		in.buf = strconv.AppendUint(in.buf, v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		in.buf = strconv.AppendFloat(in.buf, v.Float(), 'g', -1, t.Bits())
	case reflect.Complex64, reflect.Complex128:
		in.buf = append(in.buf, strconv.FormatComplex(v.Complex(), 'g', -1, t.Bits())...)
	case reflect.String:
		in.buf = strconv.AppendQuote(in.buf, v.String())
	case reflect.Interface:
		in.value(v.Elem())
	case reflect.Pointer:
		if v.IsNil() {
			in.buf = append(in.buf, "("+typeName(t)+")(nil)"...)
			return
		}
		in.enter(ref{v.Pointer(), t, 0}, func() {
			in.buf = append(in.buf, '&')
			in.value(v.Elem())
		})
	case reflect.Slice:
		if v.IsNil() {
			in.buf = append(in.buf, typeName(t)+"(nil)"...)
			return
		}
		in.enter(ref{v.Pointer(), t, v.Len()}, func() { in.items(v) })
	case reflect.Array:
		in.items(v)
	case reflect.Map:
		if v.IsNil() {
			in.buf = append(in.buf, typeName(t)+"(nil)"...)
			return
		}
		in.enter(ref{v.Pointer(), t, 0}, func() { in.mapValue(v) })
	case reflect.Struct:
		in.buf = append(in.buf, typeName(t)+"{"...)
		for i := range v.NumField() {
			if i > 0 {
				in.buf = append(in.buf, ", "...)
			}
			in.buf = append(in.buf, t.Field(i).Name+": "...)
			in.value(v.Field(i))
		}
		in.buf = append(in.buf, '}')
	case reflect.Func:
		in.buf = append(in.buf, "<func "+typeName(t)+">"...)
	case reflect.Chan:
		in.buf = append(in.buf, "<chan "+typeName(t)+">"...)
	default:
		in.buf = append(in.buf, "<"+typeName(t)+">"...)
	}
}

// enter runs body with r marked open, and writes <cycle> instead when r is
// already open.
func (in *inspector) enter(r ref, body func()) {
	if in.open[r] {
		in.buf = append(in.buf, "<cycle>"...)
		return
	}
	in.open[r] = true
	defer delete(in.open, r)
	body()
}

func (in *inspector) items(v reflect.Value) {
	in.buf = append(in.buf, typeName(v.Type())+"{"...)
	for i := range v.Len() {
		if len(in.buf) > displayLimit {
			break
		}
		if i > 0 {
			in.buf = append(in.buf, ", "...)
		}
		in.value(v.Index(i))
	}
	in.buf = append(in.buf, '}')
}

func (in *inspector) mapValue(v reflect.Value) {
	type entry struct {
		key string
		val reflect.Value
	}
	entries := make([]entry, 0, v.Len())
	for it := v.MapRange(); it.Next(); {
		key := inspector{open: in.open}
		key.value(it.Key())
		entries = append(entries, entry{string(key.buf), it.Value()})
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.key, b.key) })
	in.buf = append(in.buf, typeName(v.Type())+"{"...)
	for i, e := range entries {
		if len(in.buf) > displayLimit {
			break
		}
		if i > 0 {
			in.buf = append(in.buf, ", "...)
		}
		in.buf = append(in.buf, e.key+": "...)
		in.value(e.val)
	}
	in.buf = append(in.buf, '}')
}
