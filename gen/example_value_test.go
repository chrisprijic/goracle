package gen_test

import (
	"fmt"
	"math"
	"math/big"

	"github.com/chrisprijic/goracle/gen"
)

// The type of the bounds is the type of the values.
func ExampleInteger() {
	fmt.Println(gen.SampleSeed(gen.Integer(-1000, 1000), 1, 8))
	fmt.Println(gen.SampleSeed(gen.Integer[uint8](0, math.MaxUint8), 1, 8))
	// Output:
	// [-822 7 5 1000 -540 1000 300 0]
	// [86 4 0 248 55 255 219 2]
}

// Each power of two in the range comes up as often as another, so many values
// are tiny.
func ExampleFloat() {
	fmt.Println(gen.SampleSeed(gen.Float(0.0, 1), 1, 4))
	fmt.Println(gen.SampleSeed(gen.Float[float32](-10, 10), 1, 4))
	// Output:
	// [3.198944902762804e-281 8.4e-323 7.4e-323 1]
	// [-9.883707e-07 3.1e-44 2.4e-44 10]
}

func ExampleBool() {
	fmt.Println(gen.SampleSeed(gen.Bool(), 1, 6))
	// Output:
	// [true false false false true false]
}

func ExampleBigInt() {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(30), nil)
	for _, n := range gen.SampleSeed(gen.BigInt(big.NewInt(0), max), 1, 4) {
		fmt.Println(n)
	}
	// Output:
	// 112962598896293759609814489467
	// 27
	// 25
	// 1000000000000000000000000000000
}

// Constant holds a part still while the others vary.
func ExampleConstant() {
	type call struct {
		Method string
		Tries  int
	}
	calls := gen.StructOf[call](gen.Constant("GET"), gen.Integer(1, 5))
	fmt.Println(gen.SampleSeed(calls, 1, 4))
	// Output:
	// [{GET 1} {GET 3} {GET 3} {GET 5}]
}

// It shrinks toward the first value, so put the simplest one there.
func ExampleConstantFrom() {
	statuses := gen.ConstantFrom("draft", "live", "archived")
	fmt.Println(gen.SampleSeed(statuses, 1, 5))
	// Output:
	// [live archived archived live draft]
}

// The kinds of number that a parser treats differently, each as likely.
func ExampleOneOf() {
	numbers := gen.OneOf(
		gen.Constant(0),
		gen.Integer(1, 9),
		gen.Integer(math.MinInt, -1),
	)
	fmt.Println(gen.SampleSeed(numbers, 1, 6))
	// Output:
	// [6 -2514550760986477140 -9223372036854775758 9 0 9]
}

func ExamplePtr() {
	for _, limit := range gen.SampleSeed(gen.Ptr(gen.Integer(1, 99)), 4, 5) {
		if limit == nil {
			fmt.Println("no limit")
			continue
		}
		fmt.Println("at most", *limit)
	}
	// Output:
	// no limit
	// at most 68
	// no limit
	// no limit
	// at most 36
}

func ExampleString() {
	names := gen.String(gen.Integer('a', 'z'), 1, 8)
	fmt.Println(gen.SampleSeed(names, 1, 5))
	// Output:
	// [sasovph ecelw ale a dfzwvnpq]
}

func ExampleASCII() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.String(gen.ASCII(), 5, 5), 1, 4))
	// Output:
	// ["y\x05\x00\x02\x06" ",\x06\x03\x06~" "~\x03\x01J\x1d" "(\x00ty\x04"]
}

func ExamplePrintableASCII() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.String(gen.PrintableASCII(), 5, 5), 1, 4))
	// Output:
	// ["x% '&" "r&#&I" "}#!J+" "~ qx$"]
}

func ExampleRune() {
	for _, r := range gen.SampleSeed(gen.Rune(), 1, 5) {
		fmt.Printf("%U ", r)
	}
	// Output:
	// U+18B1A U+0012 U+0010 U+10FFFF U+3EFE5
}

func ExampleSlice() {
	for _, scores := range gen.SampleSeed(gen.Slice(gen.Integer(0, 10), 0, 6), 1, 4) {
		fmt.Println(scores)
	}
	// Output:
	// []
	// [2 3 2 4 9 2]
	// [0 4]
	// [0 9 7 2 2 2]
}

// No two users share an ID, though they may share a name.
func ExampleUniqueSlice() {
	type user struct {
		ID   int
		Name string
	}
	users := gen.UniqueSlice(
		gen.StructOf[user](gen.Integer(1, 9), gen.ConstantFrom("ann", "bob")),
		func(u user) int { return u.ID }, 2, 5)
	for _, us := range gen.SampleSeed(users, 1, 3) {
		fmt.Println(us)
	}
	// Output:
	// [{7 ann} {8 ann} {3 ann} {5 ann}]
	// [{3 ann} {5 ann}]
	// [{1 bob} {7 ann}]
}

func ExampleMapOf() {
	stock := gen.MapOf(gen.ConstantFrom("apple", "pear", "plum"), gen.Integer(0, 50), 1, 3)
	for _, s := range gen.SampleSeed(stock, 1, 4) {
		fmt.Println(s)
	}
	// Output:
	// map[plum:1]
	// map[apple:50 pear:5 plum:47]
	// map[plum:2]
	// map[apple:13 pear:1 plum:5]
}

// Struct names its fields, and leaves the ones it does not name zero.
func ExampleStruct() {
	type job struct {
		Name    string
		Workers int
		Debug   bool
	}
	jobs := gen.Struct(
		gen.Field(func(j *job) *int { return &j.Workers }, gen.Integer(1, 8)),
		gen.Field(func(j *job) *string { return &j.Name }, gen.ConstantFrom("build", "test")),
	)
	for _, j := range gen.SampleSeed(jobs, 1, 3) {
		fmt.Printf("%+v\n", j)
	}
	// Output:
	// {Name:build Workers:7 Debug:false}
	// {Name:build Workers:3 Debug:false}
	// {Name:build Workers:3 Debug:false}
}

// Field also reaches a field of a struct inside, and leaves the rest of it
// zero.
func ExampleField() {
	type size struct{ Width, Height int }
	type photo struct {
		Name string
		Size size
	}
	wide := gen.Struct(
		gen.Field(func(p *photo) *int { return &p.Size.Width }, gen.Integer(1000, 4000)),
	)
	fmt.Printf("%+v\n", gen.SampleSeed(wide, 1, 2))
	// Output:
	// [{Name: Size:{Width:1267 Height:0}} {Name: Size:{Width:1010 Height:0}}]
}
