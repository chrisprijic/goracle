package gen_test

import (
	"fmt"
	"regexp"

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

// deposit and withdraw are steps on a budget. The int is the money left.
type deposit struct{ Amount int }

func (d deposit) Check(left int) bool { return true }
func (d deposit) Run(left int) int    { return left + d.Amount }
func (d deposit) String() string      { return fmt.Sprintf("deposit(%d)", d.Amount) }

type withdraw struct{ Amount int }

func (w withdraw) Check(left int) bool { return w.Amount <= left }
func (w withdraw) Run(left int) int    { return left - w.Amount }
func (w withdraw) String() string      { return fmt.Sprintf("withdraw(%d)", w.Amount) }

func budgetSteps(max int) gen.Arbitrary[[]gen.Command[int]] {
	return gen.Commands(0, max,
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

func ExampleWeight() {
	requests := gen.OneOf(
		gen.Weight(9, gen.Constant("read")),
		gen.Constant("delete"),
	)
	deletes := 0
	for i := range 1000 {
		if requests.Draw(stream(1, i), i).Value() == "delete" {
			deletes++
		}
	}
	fmt.Println(deletes, "of 1000")
	// Output:
	// 111 of 1000
}

func ExampleSubset() {
	permissions := gen.Subset([]string{"read", "write", "admin"}, 0, 3)
	for i := range 5 {
		fmt.Println(permissions.Draw(stream(1, i), i).Value())
	}
	// Output:
	// [read write]
	// [write]
	// []
	// [write]
	// [read write admin]
}

func ExampleShuffle() {
	events := gen.Shuffle([]string{"created", "paid", "shipped"}, 3, 3)
	for i := range 3 {
		fmt.Println(events.Draw(stream(1, i), i).Value())
	}
	// Output:
	// [paid shipped created]
	// [paid shipped created]
	// [shipped created paid]
}

func ExampleStringMatching() {
	version := regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	versions := gen.StringMatching(version, 12)
	for i := range 5 {
		fmt.Println(versions.Draw(stream(1, i), i).Value())
	}
	// Output:
	// v14.183.8
	// v7332621.5.0
	// v1349.8.2006
	// v9328235.2.5
	// v3.649165.75
}
