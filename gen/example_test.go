package gen_test

import (
	"fmt"

	"github.com/chrisprijic/goracle/gen"
)

// operation joins two inputs of a calculator.
type operation struct {
	Left  any // int or operation
	Op    rune
	Right any // int or operation
}

func (o operation) String() string { return fmt.Sprintf("(%v %c %v)", o.Left, o.Op, o.Right) }

func calculator(depth int) gen.Arbitrary[any] {
	return gen.Recursive(gen.Integer(0, 9), func(self gen.Arbitrary[any]) gen.Arbitrary[operation] {
		return gen.StructOf[operation](self, gen.ConstantFrom('+', '-'), self)
	}, depth)
}

// A calculator's input is a number, or an operation on two inputs.
func ExampleRecursive() {
	inputs := calculator(3)
	for i := range 6 {
		fmt.Println(inputs.Draw(stream(1, i), i).Value())
	}
	// Output:
	// (0 + (1 - 3))
	// 8
	// 8
	// ((0 - 6) + 2)
	// (1 + ((0 + 2) + (7 + 3)))
	// 9
}

func ExampleStructOf() {
	type size struct {
		Width, Height int
		Unit          string
	}
	sizes := gen.StructOf[size](gen.Integer(1, 100), gen.Integer(1, 100), gen.ConstantFrom("px", "em"))
	fmt.Printf("%+v\n", sizes.Draw(stream(1, 0), 0).Value())
	// Output:
	// {Width:9 Height:5 Unit:px}
}
