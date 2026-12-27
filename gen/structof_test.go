package gen_test

import (
	"reflect"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

type ticket struct {
	Seat  int
	Price any
	note  *string
}

// StructOf is Struct with a Field for each field, so both draw the same
// values, shrink them alike and take the same ones back.
func TestStructOfActsAsStructWithEveryField(t *testing.T) {
	seats, notes := gen.Integer(1, 90), gen.Ptr(gen.ConstantFrom("aisle", "window"))
	positional := gen.StructOf[ticket](seats, gen.Integer(5, 50), notes)
	named := gen.Struct(
		gen.Field(func(k *ticket) *int { return &k.Seat }, seats),
		gen.Field(func(k *ticket) *any { return &k.Price }, gen.Map(gen.Integer(5, 50), func(v int) any { return v })),
		gen.Field(func(k *ticket) **string { return &k.note }, notes),
	)
	for i := range 200 {
		got, want := positional.Draw(stream(1, i), i), named.Draw(stream(1, i), i)
		if !reflect.DeepEqual(got.Value(), want.Value()) || !reflect.DeepEqual(children(got), children(want)) {
			t.Fatalf("draw %d: %+v shrinks to %+v, want %+v and %+v", i, got.Value(), children(got), want.Value(), children(want))
		}
		if back := mustBack(t, positional, got.Value()); !reflect.DeepEqual(children(back), children(got)) {
			t.Fatalf("draw %d: %+v shrinks otherwise once taken back", i, got.Value())
		}
	}
}

func TestStructOfTakeBackNamesTheField(t *testing.T) {
	tickets := gen.StructOf[ticket](gen.Integer(1, 90), gen.Integer(5, 50), gen.Constant[*string](nil))
	for _, c := range []struct {
		value ticket
		want  string
	}{
		{ticket{Seat: 91, Price: 5}, "gen.Integer at Seat: 91 is outside [1, 90]"},
		{ticket{Seat: 1, Price: "5"}, "gen.StructOf at Price: the value is string, not int"},
		{ticket{Seat: 1}, "gen.StructOf at Price: the value is <nil>, not int"},
	} {
		if _, err := tickets.TakeBack(c.value); err == nil || err.Error() != c.want {
			t.Errorf("take back %+v: got %v, want %s", c.value, err, c.want)
		}
	}
	// A nil interface is a value like any other when the part draws it.
	free := gen.StructOf[ticket](gen.Constant(1), gen.ConstantFrom[any](nil, 5), gen.Constant[*string](nil))
	mustBack(t, free, ticket{Seat: 1})
	if v := free.Draw(stream(0, 0), 0).Value(); v.Seat != 1 {
		t.Errorf("drew %+v", v)
	}
}

type meters []int

func TestStructOfRejectsInvalidParts(t *testing.T) {
	digits := gen.Integer(0, 9)
	type pair struct{ A, B int }
	type route struct{ Legs meters }
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.StructOf[int](digits) }, "gen.StructOf: int is not a struct"},
		{func() { gen.StructOf[pair](digits) }, "gen.StructOf: gen_test.pair has 2 fields, not 1"},
		{func() { gen.StructOf[pair](digits, gen.Bool()) }, "gen.StructOf: part 1 draws bool, but gen_test.pair.B is int"},
		{func() { gen.StructOf[pair](digits, nil) }, "gen.StructOf: part 1 is nil or the zero Arbitrary"},
		{func() { gen.StructOf[pair](digits, gen.Arbitrary[int]{}) }, "gen.StructOf: part 1 is nil or the zero Arbitrary"},
		// Go would assign a []int here, but a value taken back holds meters.
		{func() { gen.StructOf[route](gen.Slice(digits, 0, 2)) }, "gen.StructOf: part 0 draws []int, but gen_test.route.Legs is gen_test.meters"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}
