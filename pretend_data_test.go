package goracle

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"
	"unsafe"

	"github.com/chrisprijic/goracle/gen"
)

// The values that runner.data gives to goracle. Each entry of a table says in
// Go terms what goracle owes for it, and not by asking the package that decides.

// A pretendValue is some leaf, held in other values. The outermost comes first.
type pretendValue struct {
	In   []string // names in holders
	Leaf string   // a name in goodLeaves or badLeaves
}

// box holds anything. Its methods panic, since goracle must call none.
type box struct{ Held any }

func (box) Error() string                { panic("Error ran") }
func (box) String() string               { panic("String ran") }
func (box) MarshalJSON() ([]byte, error) { panic("MarshalJSON ran") }

// refusal is an error that fmt.Errorf can print.
type refusal struct{ Held any }

func (refusal) Error() string { return "refused" }

type Embedded struct{ Held any }

// A holder puts v in another value, where the path to it is at.
type holder struct {
	at   string
	hold func(v any) any
}

var holders = map[string]holder{
	"a slice":          {"[1]", func(v any) any { return []any{"tea", v} }},
	"an array":         {"[1]", func(v any) any { return [2]any{"tea", v} }},
	"a map":            {`["a.b"]`, func(v any) any { return map[string]any{"a.b": v, "c": "tea"} }},
	"a map by number":  {"[4]", func(v any) any { return map[int]any{4: v, 6: "tea"} }},
	"a map's key":      {"[<map key>].Held", func(v any) any { return map[any]any{&box{v}: "tea"} }},
	"a field":          {"Held", func(v any) any { return box{v} }},
	"a pointer":        {"Held", func(v any) any { return &box{v} }},
	"an embedded type": {"Embedded.Held", func(v any) any { return struct{ Embedded }{Embedded{v}} }},
	"a wrapped error":  {"err.Held", func(v any) any { return fmt.Errorf("pay: %w", refusal{v}) }},
	"a joined error":   {"errs[1].Held", func(v any) any { return errors.Join(errDriver, box{v}) }},
}

// changing are values that hold v, which their driver changes after it observes
// them. An error would be shared, not copied, so none of them is one.
var changing = map[string]struct {
	at   string
	hold func(v any) (held any, change func())
}{
	"": {"", func(v any) (any, func()) { return v, func() {} }},
	"a field": {".Held", func(v any) (any, func()) {
		held := &Embedded{v}
		return held, func() { held.Held = func() {} }
	}},
	"an item": {"[0]", func(v any) (any, func()) {
		held := []any{v}
		return held, func() { held[0] = func() {} }
	}},
	"a map": {`["it"]`, func(v any) (any, func()) {
		held := map[string]any{"it": v}
		return held, func() { held["it"] = func() {} }
	}},
	"a byte": {"[0]", func(v any) (any, func()) {
		note := []byte("tea")
		return [2]any{v, note}, func() { note[0] = 'p' }
	}},
}

// goodLeaves are data, and no two of them are the same data. Each call makes a
// new one, so that none is equal only because it is the same.
var goodLeaves = map[string]func() any{
	"nil":                         func() any { return nil },
	"true":                        func() any { return true },
	"0":                           func() any { return 0.0 },
	"negative zero":               func() any { return math.Copysign(0, -1) },
	"NaN":                         func() any { return math.NaN() },
	"infinity":                    func() any { return math.Inf(1) },
	"negative infinity":           func() any { return math.Inf(-1) },
	"an int":                      func() any { return 0 },
	"an int64":                    func() any { return int64(0) },
	"text":                        func() any { return "NaN" },
	"text that is not UTF-8":      func() any { return "a\xff" },
	"a nil slice":                 func() any { return []int(nil) },
	"an empty slice":              func() any { return []int{} },
	"a nil map":                   func() any { return map[string]int(nil) },
	"an empty map":                func() any { return map[string]int{} },
	"a map with a NaN key":        func() any { return map[float64]int{math.NaN(): 4, 1: 6} },
	"a nil pointer":               func() any { return (*int)(nil) },
	"a pointer to 0":              func() any { return new(int) },
	"a pointer to an empty slice": func() any { return &[]int{} },
	"bytes":                       func() any { return []byte{4, 6} },
	"an error":                    func() any { return errors.New("refused") },
	"an error with other text":    func() any { return errors.New("") },
	"an error of another type":    func() any { return fmt.Errorf("%w", errors.New("refused")) },
	"no time":                     func() any { return time.Time{} },
	"an unlocked mutex":           func() any { return struct{ mu sync.Mutex }{} },
	"empty hidden fields":         func() any { return purse{Paid: 4} },
	"fields of a hidden type":     func() any { return struct{ coins }{coins{4}} },
	"one pointer twice":           func() any { p := new(int); return []*int{p, p} },
	"many shared values": func() any {
		var shared any = 0
		for range 10 {
			shared = []any{shared, shared}
		}
		return shared
	},
}

// purse has fields that its JSON leaves out, which are data when empty.
type purse struct {
	Paid int
	note string
	Seen func() `json:"-"`
	*coins
}

type coins struct{ N int }

type loop struct {
	Paid int
	Next *loop
}

// A badLeaf is not data. The path to the part that is not is at.
type badLeaf struct {
	leaf    any
	at, why string
	shown   string // what a report that prints the leaf has
}

var badLeaves = func() map[string]badLeaf {
	next := &loop{}
	next.Next = &loop{Next: next}
	itself := map[string]any{}
	itself["me"] = itself
	list := make([]any, 1)
	list[0] = list
	type tea struct{ N int }
	otherTea := func() any { type tea struct{ N int }; return tea{4} }
	now := time.Unix(4, 0)
	var noInts []int
	return map[string]badLeaf{
		"a func":                         {func() {}, "", "a func is not data", "<func func()>"},
		"a nil func":                     {(func())(nil), "", "a func is not data", "<func func()>"},
		"a channel":                      {make(chan int), "", "a channel is not data", "<chan chan int>"},
		"a complex number":               {4i, "", "a complex number is not data", "4i"},
		"an unsafe pointer":              {unsafe.Pointer(new(int)), "", "an unsafe.Pointer is not data", "<unsafe.Pointer>"},
		"a cycle of pointers":            {next, "Next.Next", "a cycle is not data", "<cycle>"},
		"a map in itself":                {itself, `["me"]`, "a cycle is not data", "<cycle>"},
		"a slice in itself":              {list, "[0]", "a cycle is not data", "<cycle>"},
		"a time":                         {now, "", "time.Time is not data; record UnixNano() or a duration instead", "time.Time"},
		"an embedded time":               {struct{ time.Time }{now}, "Time", "time.Time is not data; record UnixNano() or a duration instead", "time.Time"},
		"an unexported field":            {purse{note: "gift"}, "note", "a nonzero unexported field is not data", `note: "gift"`},
		"a field that JSON skips":        {purse{Seen: func() {}}, "Seen", `a nonzero field tagged json:"-" is not data`, "Seen: <func func()>"},
		"an unexported embedded pointer": {purse{coins: &coins{4}}, "coins", "a non-nil unexported embedded pointer is not data", "N: 4"},
		"an embedded pointer to nothing": {struct{ *Quiet }{&Quiet{}}, "Quiet", "a non-nil embedded pointer whose fields are all omitted is not data: its encoding cannot tell it from nil", "Quiet"},
		"a pointer to nil":               {&noInts, "", "a non-nil pointer to a nil value is not data: its encoding cannot tell it from a nil pointer", "[]int"},
		"two types of one name":          {[]any{tea{4}, otherTea()}, "[1]", "two types share the name github.com/chrisprijic/goracle.tea, which reflection cannot tell apart", "tea"},
		"the first of two in a list":     {[]any{4, 4i, func() {}}, "[1]", "a complex number is not data", "4i"},
		"the first of two in a map":      {map[string]any{"b": func() {}, "a": 4i, "c": func() {}}, `["a"]`, "a complex number is not data", "4i"},
		"a map with a bad key and value": {map[any]any{&box{4i}: func() {}}, "[<map key>].Held", "a complex number is not data", "4i"},
	}
}()

type Quiet struct {
	N int `json:",omitempty"`
}

const tooDeepLeaf = "a value past the encoding limit"

func (v pretendValue) make() (value any) {
	if v.Leaf == tooDeepLeaf {
		value = tooDeep
	} else if good := goodLeaves[v.Leaf]; good != nil {
		value = good()
	} else {
		value = badLeaves[v.Leaf].leaf
	}
	for _, in := range slices.Backward(v.In) {
		value = holders[in].hold(value)
	}
	return value
}

// anyValue is data more often than not.
var anyValue = gen.Struct(
	gen.Field(func(v *pretendValue) *[]string { return &v.In }, gen.Slice(gen.ConstantFrom(slices.Sorted(maps.Keys(holders))...), 0, 3)),
	gen.Field(func(v *pretendValue) *string { return &v.Leaf }, gen.OneOf(
		gen.Weight(12, anyGoodLeaf),
		gen.Weight(4, gen.ConstantFrom(slices.Sorted(maps.Keys(badLeaves))...)),
		gen.Weight(1, gen.Constant(tooDeepLeaf)),
	)),
)

var anyGoodLeaf = gen.ConstantFrom(slices.Sorted(maps.Keys(goodLeaves))...)

// path is where v's first part that is not data is, as goracle writes it after
// what holds v.
func (v pretendValue) path() (path string) {
	var parts []string
	for _, in := range v.In {
		parts = append(parts, holders[in].at)
	}
	for _, part := range append(parts, badLeaves[v.Leaf].at) {
		if part != "" && part[0] != '[' {
			part = "." + part
		}
		path += part
	}
	return path
}
