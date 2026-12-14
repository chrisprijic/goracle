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

// typeName writes a type as Go source would, with full package paths, such
// as []example.com/quota.Op. It names the dynamic type of a tagged
// interface value.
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
	case reflect.Interface:
		if t.NumMethod() == 0 {
			return "interface {}"
		}
	}
	return t.String()
}

// named holds the types that Decode can build from a name. Go cannot look a
// type up by name at run time, so this is the predeclared types, error, and
// the standard library errors that stdErrors rebuilds.
var named = map[string]reflect.Type{}

var registered sync.Map

// Register adds a concrete interface member to this process's replay vocabulary.
func Register[T any]() {
	t := reflect.TypeFor[T]()
	name := typeName(t)
	if old, loaded := registered.LoadOrStore(name, t); loaded && old != t {
		panic("ambiguous replay type " + name)
	}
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
