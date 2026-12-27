package gen_test

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

type (
	grade  string
	serial [2]byte
	shape  interface{ sides() int }
	square struct{ Side int }
	piece  struct {
		ID    serial
		Grade grade
		Count int32
		Spare int32
	}
	kit struct {
		ID     serial
		Pieces []piece
		Parent *serial
		Stock  map[grade]uint8
		Pair   [2]piece
		Name   string
		Gift   bool
		Cut    shape
	}
)

func (s square) sides() int { return 4 }

var (
	serials = gen.MapBack(gen.Integer[uint16](0, math.MaxUint16),
		func(n uint16) serial { return serial{byte(n >> 8), byte(n)} },
		func(s serial) (uint16, bool) { return uint16(s[0])<<8 | uint16(s[1]), true })
	grades  = gen.ConstantFrom[grade]("a", "b", "c")
	squares = gen.StructOf[square](gen.Integer(1, 9))
	counts  = gen.Integer[int32](1, 9)
	kits    = gen.Rules{serials, grades, gen.Override[kit]("Cut", squares), gen.Override[piece]("Count", counts)}
)

// Derive is what one would write by hand with a generator for each field, so
// both draw the same values, shrink them alike and take the same ones back.
func TestDeriveActsAsTheGeneratorWrittenByHand(t *testing.T) {
	pieces := gen.StructOf[piece](serials, grades, counts, gen.Integer[int32](math.MinInt32, math.MaxInt32))
	pairs := gen.MapBack(gen.StructOf[struct{ A, B piece }](pieces, pieces),
		func(p struct{ A, B piece }) [2]piece { return [2]piece{p.A, p.B} },
		func(p [2]piece) (struct{ A, B piece }, bool) { return struct{ A, B piece }{p[0], p[1]}, true })
	byHand := gen.StructOf[kit](
		serials,
		gen.Slice(pieces, 0, 5),
		gen.Ptr(serials),
		gen.MapOf(grades, gen.Integer[uint8](0, 255), 0, 5),
		pairs,
		gen.String(gen.PrintableRune(), 0, 10),
		gen.Bool(),
		squares,
	)
	derived := gen.Derive[kit](kits)
	for i := range 200 {
		got, want := derived.Draw(stream(1, i), i), byHand.Draw(stream(1, i), i)
		if !reflect.DeepEqual(got.Value(), want.Value()) || !reflect.DeepEqual(children(got), children(want)) {
			t.Fatalf("draw %d: %+v and its shrinks are not those of %+v", i, got.Value(), want.Value())
		}
		back, wantBack := mustBack(t, derived, got.Value()), mustBack(t, byHand, got.Value())
		if !reflect.DeepEqual(back.Value(), got.Value()) || !reflect.DeepEqual(children(back), children(wantBack)) {
			t.Fatalf("draw %d: %+v shrinks otherwise once taken back", i, got.Value())
		}
	}
}

func TestDeriveHasRulesForTheBasicTypes(t *testing.T) {
	type numbers struct {
		B    bool
		S    string
		I    int
		I8   int8
		I16  int16
		I32  int32
		I64  int64
		U    uint
		U8   uint8
		U16  uint16
		U32  uint32
		U64  uint64
		F32  float32
		F64  float64
		None struct{}
	}
	everything := gen.Derive[numbers]()
	varied := make([]map[any]bool, reflect.TypeFor[numbers]().NumField())
	for _, v := range gen.SampleSeed(everything, 1, 500) {
		if n := len([]rune(v.S)); n > 10 {
			t.Fatalf("drew a string of %d characters", n)
		}
		for i := range varied {
			if varied[i] == nil {
				varied[i] = map[any]bool{}
			}
			varied[i][reflect.ValueOf(v).Field(i).Interface()] = true
		}
	}
	for i, values := range varied[:14] {
		if want := []int{2, 100}[min(i, 1)]; len(values) < want {
			t.Errorf("field %d has %d different values", i, len(values))
		}
	}
	for _, v := range []numbers{
		{I: math.MinInt, I8: math.MinInt8, I16: math.MinInt16, I32: math.MinInt32, I64: math.MinInt64, F32: -math.MaxFloat32, F64: -math.MaxFloat64},
		{true, "0123456789", math.MaxInt, math.MaxInt8, math.MaxInt16, math.MaxInt32, math.MaxInt64, math.MaxUint,
			math.MaxUint8, math.MaxUint16, math.MaxUint32, math.MaxUint64, math.MaxFloat32, math.MaxFloat64, struct{}{}},
	} {
		mustBack(t, everything, v)
	}
	if _, err := everything.TakeBack(numbers{F64: math.Inf(1)}); err == nil {
		t.Error("took back an infinity")
	}
}

func TestDeriveTakesBackNilAndNamesThePlaceOfARefusal(t *testing.T) {
	derived := gen.Derive[kit](kits)
	good := kit{Cut: square{1}, Pair: [2]piece{{Grade: "a", Count: 1}, {Grade: "b", Count: 2}}}
	if v := mustBack(t, derived, good).Value(); !reflect.DeepEqual(v, good) {
		t.Errorf("%+v came back as %+v", good, v)
	}
	for _, c := range []struct {
		change func(*kit)
		want   string
	}{
		{func(k *kit) { k.Pieces = []piece{{Grade: "a", Count: 10}} }, "gen.Integer at Pieces[0].Count: 10 is outside [1, 9]"},
		{func(k *kit) { k.Pair[1].Count = 0 }, "gen.Integer at Pair[1].Count: 0 is outside [1, 9]"},
		{func(k *kit) { k.Pieces = make([]piece, 6) }, "gen.Slice at Pieces: length 6 is outside [0, 5]"},
		{func(k *kit) { k.Stock = map[grade]uint8{"a": 0, "b": 0, "c": 0, "d": 0, "e": 0, "f": 0} }, "gen.MapOf at Stock: size 6 is outside [0, 5]"},
		{func(k *kit) { k.Cut = nil }, "gen.Override at Cut: the value is <nil>, not gen_test.square"},
		{func(k *kit) { k.Stock = map[grade]uint8{"z": 1} }, `gen.ConstantFrom at Stock["z"]: the value is none of the 3 constants`},
	} {
		bad := good
		c.change(&bad)
		if _, err := derived.TakeBack(bad); err == nil || err.Error() != c.want {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
}

// An empty struct takes no memory, so a slice of them can be longer than any
// slice that a generator could copy it to.
func TestDeriveRefusesAHugeSlice(t *testing.T) {
	const huge = math.MaxInt
	_, got := gen.Derive[[]struct{}]().TakeBack(make([]struct{}, huge))
	_, want := gen.Slice(gen.Constant(struct{}{}), 0, 5).TakeBack(make([]struct{}, huge))
	if got == nil || got.Error() != want.Error() {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The last rule wins, whether the rules come one by one or in Rules.
func TestDeriveLaterRulesReplaceEarlierOnes(t *testing.T) {
	ones := gen.Constant(piece{Grade: "a", Count: 1})
	for _, c := range []struct {
		name  string
		rules gen.Rules
		holds func(piece) bool
	}{
		{"a type", gen.Rules{kits, gen.Constant[grade]("z")}, func(p piece) bool { return p.Grade == "z" }},
		{"a basic type", gen.Rules{kits, gen.Constant[int32](7)}, func(p piece) bool { return p.Spare == 7 && p.Count <= 9 }},
		{"a field", gen.Rules{kits, gen.Override[piece]("Count", gen.Constant[int32](12))}, func(p piece) bool { return p.Count == 12 }},
		{"a struct with an override", gen.Rules{kits, ones}, func(p piece) bool { return p == piece{Grade: "a", Count: 1} }},
		{"T itself", gen.Rules{ones}, func(p piece) bool { return p == piece{Grade: "a", Count: 1} }},
	} {
		for _, p := range gen.SampleSeed(gen.Derive[piece](c.rules...), 1, 100) {
			if !c.holds(p) {
				t.Errorf("%s: drew %+v", c.name, p)
				break
			}
		}
	}
}

// Rules that one struct has no use for do not stand in its way.
func TestDeriveIgnoresRulesThatItDoesNotNeed(t *testing.T) {
	type label struct{ Grade grade }
	for _, l := range gen.SampleSeed(gen.Derive[label](kits), 1, 100) {
		if l.Grade < "a" || l.Grade > "c" {
			t.Fatalf("drew %+v", l)
		}
	}
}

type base struct{ Level int8 }

type account struct {
	base
	_       int
	Owner   *base
	balance int
	Changes func()
}

// An Override reaches an unexported field, and one whose kind has no rule.
func TestDeriveDrawsUnexportedFieldsThatAreOverridden(t *testing.T) {
	accounts := gen.Derive[account](
		gen.Integer[int8](1, 3),
		gen.Override[account]("balance", gen.Integer(5, 6)),
		gen.Override[account]("Changes", gen.Constant[func()](nil)),
	)
	for _, a := range gen.SampleSeed(accounts, 1, 100) {
		if a.Level < 1 || a.Level > 3 || a.balance < 5 || a.balance > 6 || a.Owner != nil && a.Owner.Level < 1 {
			t.Fatalf("drew %+v", a)
		}
	}
	mustBack(t, accounts, account{base: base{2}, balance: 5})
	if _, err := accounts.TakeBack(account{base: base{2}, balance: 4}); err == nil {
		t.Error("took back a balance of 4")
	}
}

// Values that are not data draw and shrink, and are taken back when their rule
// can do it.
func TestDeriveDoesNotNeedData(t *testing.T) {
	type visit struct{ At []time.Time }
	first := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	visits := gen.Derive[visit](gen.Date(first, first.AddDate(1, 0, 0)))
	mustBack(t, visits, visit{[]time.Time{first, first.AddDate(0, 6, 0)}})
}

type wagon struct {
	Value uint8
	Next  *wagon
}

func (c *wagon) length() int {
	if c == nil {
		return 0
	}
	return 1 + c.Next.length()
}

func TestDeriveInsideRecursive(t *testing.T) {
	chains := gen.Recursive(
		gen.Derive[wagon](gen.Override[wagon]("Next", gen.Constant[*wagon](nil))),
		func(self gen.Arbitrary[wagon]) gen.Arbitrary[wagon] {
			return gen.Derive[wagon](gen.Override[wagon]("Next", gen.Ptr(self)))
		}, 5)
	long := func(c wagon) bool { return c.length() >= 3 }
	tree, _ := failing(t, chains, long)
	small, _ := shrink(tree, long)
	if v := small.Value(); v.length() != 3 || v.Value != 0 || v.Next.Value != 0 {
		t.Errorf("shrank to %+v", v)
	}
	mustBack(t, chains, wagon{1, &wagon{2, nil}})
}

func TestDerivePanicsOnMissingAndInvalidRules(t *testing.T) {
	type order struct {
		Pieces []piece
		Parent *serial
		At     time.Time
		Do     func(any)
		Any    any
		Next   []order
		Index  map[grade]time.Duration
	}
	const orders = `gen.Derive[gen_test.order]: no rule for
	gen_test.serial at order.Pieces[].ID: a named type may not allow every array
	gen_test.grade at order.Pieces[].Grade: a named type may not allow every string
	time.Time at order.At: its field wall is unexported
	func(interface {}) at order.Do: Derive has no rule of its own for this kind, func
	interface {} at order.Any: Derive has no rule of its own for this kind, interface
	gen_test.order at order.Next[]: it holds itself, so draw it with Recursive
	time.Duration at order.Index[]: a named type may not allow every int64`
	digits := gen.Integer(0, 9)
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.Derive[order]() }, orders},
		{func() { gen.Derive[[]map[grade]int]() }, "gen.Derive[[]map[gen_test.grade]int]: no rule for\n\tgen_test.grade at T[][key]: a named type may not allow every string"},
		{func() { gen.Derive[square](nil) }, "gen.Derive: a rule is nil"},
		{func() { gen.Derive[square](gen.Rules{nil}) }, "gen.Derive: a rule is nil"},
		{func() { gen.Derive[square](gen.Arbitrary[int]{}) }, "gen.Derive: the rule for int is the zero Arbitrary"},
		{func() { gen.Derive[square](squares, gen.Override[square]("Side", digits)) }, "gen.Derive: the override of gen_test.square.Side follows a rule that draws the whole gen_test.square"},
		{func() { gen.Override[int]("Side", digits) }, "gen.Override: int is not a struct"},
		{func() { gen.Override[square]("Size", digits) }, `gen.Override: gen_test.square has no field "Size" of its own`},
		{func() { gen.Override[account]("Level", gen.Integer[int8](0, 1)) }, `gen.Override: gen_test.account has no field "Level" of its own`},
		{func() { gen.Override[account]("_", digits) }, `gen.Override: gen_test.account has no field "_" of its own`},
		{func() { gen.Override[square]("Side", grades) }, "gen.Override: a draws gen_test.grade, but gen_test.square.Side is int"},
		{func() { gen.Override[square]("Side", gen.Arbitrary[int]{}) }, "gen.Override: a is the zero Arbitrary"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}

type disc struct{ Side int }

func (disc) sides() int { return 1 }

// An interface can hold nil, and values of several types that look alike, as
// an element, a target of a pointer, a field and a key.
func TestDeriveDrawsInterfaces(t *testing.T) {
	type table struct {
		Top  shape
		Legs []shape
		Mat  *shape
		Seat map[shape]shape
	}
	shapes := gen.ConstantFrom[shape](nil, square{1}, disc{1})
	tables := gen.Derive[table](shapes)
	nils := 0
	for _, v := range gen.SampleSeed(tables, 1, 200) {
		if v.Top == nil && slices.Contains(v.Legs, nil) {
			nils++
		}
		if v.Mat == nil || *v.Mat != nil {
			mustBack(t, tables, v)
		}
	}
	if nils == 0 {
		t.Error("never drew nil")
	}
	both := table{Seat: map[shape]shape{square{1}: nil, disc{1}: square{1}, nil: disc{1}}}
	if v := mustBack(t, tables, both).Value(); !reflect.DeepEqual(v, both) {
		t.Errorf("%v came back as %v", both, v)
	}
}

// A map is one of its keys' order, so a value taken back shrinks the same way
// each time, for a key type of any kind.
func TestDeriveTakesMapsBackInOneOrder(t *testing.T) {
	type spot struct{ X, Y int8 }
	spots := gen.Derive[map[spot]serial](serials)
	numbers, byHand := gen.Derive[map[int]bool](), gen.MapOf(gen.Integer(math.MinInt, math.MaxInt), gen.Bool(), 0, 5)
	ten := map[int]bool{1: true, 10: true, -1: true, 100: false}
	if !reflect.DeepEqual(children(mustBack(t, numbers, ten)), children(mustBack(t, byHand, ten))) {
		t.Error("shrinks in another order than gen.MapOf")
	}
	m := map[spot]serial{{3, 1}: {1}, {1, 2}: {2}, {2, 9}: {3}, {-4, 0}: {4}}
	want := fmt.Sprint(children(mustBack(t, spots, m)))
	for range 20 {
		if got := fmt.Sprint(children(mustBack(t, spots, m))); got != want {
			t.Fatalf("shrinks to %s, and then to %s", want, got)
		}
	}
	if !slices.ContainsFunc(children(mustBack(t, spots, m)), func(m map[spot]serial) bool { return len(m) == 0 }) {
		t.Error("does not shrink to the empty map")
	}
}
