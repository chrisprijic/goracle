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

// command is one step on a budget. Commands needs Check and Next, where the
// int is the money left. A test needs Run, to take the step on a real one.
type command interface {
	gen.Command[int]
	Run(real *budget)
}

type deposit struct{ Amount int }

func (d deposit) Check(int) bool    { return true }
func (d deposit) Next(left int) int { return left + d.Amount }
func (d deposit) Run(real *budget)  { real.deposit(d.Amount) }
func (d deposit) String() string    { return fmt.Sprintf("deposit(%d)", d.Amount) }

type withdraw struct{ Amount int }

func (w withdraw) Check(left int) bool { return w.Amount <= left }
func (w withdraw) Next(left int) int   { return left - w.Amount }
func (w withdraw) Run(real *budget)    { real.withdraw(w.Amount) }
func (w withdraw) String() string      { return fmt.Sprintf("withdraw(%d)", w.Amount) }

// budget has a fault: only its first withdrawal counts.
type budget struct {
	left  int
	taken bool
}

func (b *budget) deposit(n int) { b.left += n }

func (b *budget) withdraw(n int) {
	if !b.taken {
		b.left -= n
	}
	b.taken = true
}

func budgetSteps(max int) gen.Arbitrary[[]command] {
	return gen.Commands[command](0, max,
		gen.StructOf[deposit](gen.Integer(1, 100)),
		gen.StructOf[withdraw](gen.Integer(1, 100)))
}

// A budget never pays out more than it holds, so a withdrawal comes only
// after the deposits that cover it.
func ExampleCommands() {
	steps := budgetSteps(5)
	for i := range 5 {
		fmt.Println(steps.Draw(stream(2, i), i).Value())
	}
	// Output:
	// [deposit(18) deposit(51) deposit(72) withdraw(35) withdraw(13)]
	// [deposit(74) deposit(30)]
	// [deposit(94) withdraw(93) deposit(11) withdraw(1) deposit(96)]
	// []
	// [deposit(77) deposit(34)]
}
