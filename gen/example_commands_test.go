package gen_test

import (
	"fmt"

	"github.com/chrisprijic/goracle/gen"
)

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
	for _, v := range gen.SampleSeed(steps, 2, 5) {
		fmt.Println(v)
	}
	// Output:
	// [deposit(18) deposit(51) deposit(72) withdraw(35) withdraw(13)]
	// [deposit(74) deposit(30)]
	// [deposit(94) withdraw(93) deposit(11) withdraw(1) deposit(96)]
	// []
	// [deposit(77) deposit(34)]
}
