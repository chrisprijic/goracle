package data

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

var (
	anyType      = reflect.TypeFor[any]()
	anyMapType   = reflect.TypeFor[map[string]any]()
	anySliceType = reflect.TypeFor[[]any]()
	boolType     = reflect.TypeFor[bool]()
	errorType    = reflect.TypeFor[error]()
	float64Type  = reflect.TypeFor[float64]()
	stringType   = reflect.TypeFor[string]()
)

// typeName writes a type as Go source would, with the full package path at
// every level, such as []example.com/quota.Op or
// struct { X *html/template.Template }. Distinct types get distinct names,
// except function-local types of one name, which reflection cannot tell
// apart. nameOf refuses those.
func typeName(t reflect.Type) string {
	if t == nil {
		return "nil"
	}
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
	case reflect.Chan:
		switch e := t.Elem(); {
		case t.ChanDir() == reflect.RecvDir:
			return "<-chan " + typeName(e)
		case t.ChanDir() == reflect.SendDir:
			return "chan<- " + typeName(e)
		case e.Kind() == reflect.Chan && e.Name() == "" && e.ChanDir() == reflect.RecvDir:
			return "chan (" + typeName(e) + ")"
		}
		return "chan " + typeName(t.Elem())
	case reflect.Func:
		return "func" + signature(t)
	case reflect.Interface:
		methods := make([]string, t.NumMethod())
		for i := range methods {
			m := t.Method(i)
			methods[i] = qualified(m.PkgPath, m.Name) + signature(m.Type)
		}
		return braced("interface", methods)
	case reflect.Struct:
		fields := make([]string, t.NumField())
		for i := range fields {
			f := t.Field(i)
			fields[i] = typeName(f.Type)
			if !f.Anonymous {
				fields[i] = qualified(f.PkgPath, f.Name) + " " + fields[i]
			}
			if f.Tag != "" {
				fields[i] += " " + strconv.Quote(string(f.Tag))
			}
		}
		return braced("struct", fields)
	}
	return t.String()
}

// qualified prefixes an unexported field or method name with its package
// path, which is part of its identity.
func qualified(pkgPath, name string) string {
	if pkgPath == "" {
		return name
	}
	return pkgPath + "." + name
}

func braced(kind string, parts []string) string {
	if len(parts) == 0 {
		return kind + " {}"
	}
	return kind + " { " + strings.Join(parts, "; ") + " }"
}

// signature writes a func type's parameters and results.
func signature(t reflect.Type) string {
	in := make([]string, t.NumIn())
	for i := range in {
		in[i] = typeName(t.In(i))
	}
	if t.IsVariadic() {
		in[len(in)-1] = "..." + typeName(t.In(len(in)-1).Elem())
	}
	out := make([]string, t.NumOut())
	for i := range out {
		out[i] = typeName(t.Out(i))
	}
	s := "(" + strings.Join(in, ", ") + ")"
	switch len(out) {
	case 0:
		return s
	case 1:
		return s + " " + out[0]
	}
	return s + " (" + strings.Join(out, ", ") + ")"
}

// names maps every type name this process wrote as an identity, or
// registered, to its type.
var names sync.Map

// nameOf returns typeName(t) to write as t's identity, in a type tag or a
// frame. It refuses a name that already stood for another type in this
// process, as two function-local types of one name do, because the name
// would then identify neither.
func nameOf(t reflect.Type) (string, error) {
	name := typeName(t)
	if known, _ := names.LoadOrStore(name, t); known != t {
		return "", fail("the type name " + name + " already stands for another type in this process")
	}
	return name, nil
}

// named holds the types that Decode can build from a name. Go cannot look a
// type up by name at run time, so this is the predeclared types, error, and
// the standard library errors that stdErrors rebuilds.
var named = map[string]reflect.Type{}

// registered holds the types Register added to the names Decode can build.
var registered sync.Map

// Register adds a concrete interface member to this process's replay vocabulary.
func Register[T any]() {
	t := reflect.TypeFor[T]()
	name, err := nameOf(t)
	if err != nil {
		panic("ambiguous replay type: " + err.Error())
	}
	registered.Store(name, t)
}

// resolve parses a name that typeName wrote. It builds pointer, slice,
// array, and map types around the types in named.
func resolve(s string) (reflect.Type, bool) {
	if t, ok := registered.Load(s); ok {
		return t.(reflect.Type), true
	}
	switch {
	case s == "interface {}":
		return anyType, true
	case strings.HasPrefix(s, "*"):
		t, ok := resolve(s[1:])
		if !ok {
			return nil, false
		}
		return reflect.PointerTo(t), true
	case strings.HasPrefix(s, "[]"):
		t, ok := resolve(s[2:])
		if !ok {
			return nil, false
		}
		return reflect.SliceOf(t), true
	case strings.HasPrefix(s, "map["):
		depth := 1
		for i := 4; i < len(s); i++ {
			switch s[i] {
			case '[':
				depth++
			case ']':
				depth--
			}
			if depth == 0 {
				k, okK := resolve(s[4:i])
				v, okV := resolve(s[i+1:])
				if !okK || !okV || !k.Comparable() {
					return nil, false
				}
				return reflect.MapOf(k, v), true
			}
		}
		return nil, false
	case strings.HasPrefix(s, "["):
		count, rest, ok := strings.Cut(s[1:], "]")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || n < 0 {
			return nil, false
		}
		t, ok := resolve(rest)
		if !ok {
			return nil, false
		}
		return reflect.ArrayOf(n, t), true
	}
	t, ok := named[s]
	return t, ok
}

// rebuild decodes the form that encoder.opaque wrote for a standard library
// error and calls the constructor that made it.
type rebuild func(node any) (error, error)

// stdErrors covers the errors that errors.New, fmt.Errorf with %w, and
// errors.Join return. Their fields are unexported, so only their own
// constructors can build them.
var stdErrors map[reflect.Type]rebuild

// wrapsAll rejects a null wrapped error, which the constructors would drop
// or print instead of wrapping.
func wrapsAll(errs []error) error {
	for i, err := range errs {
		if err == nil {
			return within(fail("a wrapped error cannot be null"), "errs["+strconv.Itoa(i)+"]")
		}
	}
	return nil
}

func init() {
	stdErrors = map[reflect.Type]rebuild{
		reflect.TypeOf(errors.New("")): func(node any) (error, error) {
			var f struct {
				S string `json:"s"`
			}
			if err := decodeNode(&f, node); err != nil {
				return nil, err
			}
			return errors.New(f.S), nil
		},
		reflect.TypeOf(fmt.Errorf("%w", io.EOF)): func(node any) (error, error) {
			var f struct {
				Msg string `json:"msg"`
				Err error  `json:"err"`
			}
			if err := decodeNode(&f, node); err != nil {
				return nil, err
			}
			if f.Err == nil {
				return nil, within(fail("a wrapped error cannot be null"), "err")
			}
			// %.0w wraps the error and prints none of its text, so the
			// message stays exactly Msg.
			return fmt.Errorf("%s%.0w", f.Msg, f.Err), nil
		},
		reflect.TypeOf(fmt.Errorf("%w%w", io.EOF, io.EOF)): func(node any) (error, error) {
			var f struct {
				Msg  string  `json:"msg"`
				Errs []error `json:"errs"`
			}
			if err := decodeNode(&f, node); err != nil {
				return nil, err
			}
			if err := wrapsAll(f.Errs); err != nil {
				return nil, err
			}
			args := []any{f.Msg}
			for _, e := range f.Errs {
				args = append(args, e)
			}
			return fmt.Errorf("%s"+strings.Repeat("%.0w", len(f.Errs)), args...), nil
		},
		reflect.TypeOf(errors.Join(io.EOF)): func(node any) (error, error) {
			var f struct {
				Errs []error `json:"errs"`
			}
			if err := decodeNode(&f, node); err != nil {
				return nil, err
			}
			if err := wrapsAll(f.Errs); err != nil {
				return nil, err
			}
			return errors.Join(f.Errs...), nil
		},
	}
	for _, t := range []reflect.Type{
		boolType, stringType, errorType,
		reflect.TypeFor[int](), reflect.TypeFor[int8](), reflect.TypeFor[int16](),
		reflect.TypeFor[int32](), reflect.TypeFor[int64](),
		reflect.TypeFor[uint](), reflect.TypeFor[uint8](), reflect.TypeFor[uint16](),
		reflect.TypeFor[uint32](), reflect.TypeFor[uint64](), reflect.TypeFor[uintptr](),
		reflect.TypeFor[float32](), float64Type,
	} {
		named[typeName(t)] = t
	}
	for t := range stdErrors {
		named[typeName(t.Elem())] = t.Elem()
	}
}
