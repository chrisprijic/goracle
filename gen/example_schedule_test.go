package gen_test

import (
	"context"
	"fmt"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

// A buy takes Count items from a stock. As a gen.Command it says when it may
// run and what is left after it.
type buy struct{ Count int }

func (b buy) Check(left int) bool { return b.Count <= left }
func (b buy) Run(left int) int    { return left - b.Count }

// stock reads and writes its number in two steps, as a program does that keeps
// it in a database. Between them, another buy can run.
type stock struct{ left int }

func (s *stock) buy(steps *goracle.Scheduler, who string, count int) {
	steps.Schedule(who+" reads", func() {
		left := s.left
		steps.Schedule(who+" writes", func() { s.left = left - count })
	})
}

// A sale is a list of buys that all start at once, and the choices that decide
// whose step comes next.
type sale struct {
	Buys  []gen.Command[int]
	Order []uint64
}

// The buys come from gen.Commands, so the stock covers them in any order. The
// order is a list of numbers, so a sale runs the same way each time, and it
// shrinks like any other value.
func Example_schedule() {
	const full = 10
	sales := gen.StructOf[sale](
		gen.Commands(full, 3, gen.StructOf[buy](gen.Integer(1, 5))),
		gen.Slice(gen.Integer[uint64](0, 2), 0, 6),
	)
	for _, r := range gen.SampleSeed(sales, 1, 100) {
		want, shop := full, stock{full}
		steps := goracle.ScheduleFrom(context.Background(), r.Order)
		for i, b := range r.Buys {
			want = b.Run(want)
			shop.buy(steps, string(rune('A'+i)), b.(buy).Count)
		}
		steps.WaitIdle()
		if shop.left != want {
			fmt.Printf("%v leave %d of %d, not %d\n", r.Buys, shop.left, full, want)
			for _, step := range steps.Released() {
				fmt.Println(" ", step)
			}
			return
		}
	}
	// Output:
	// [{4} {1}] leave 9 of 10, not 5
	//   A reads
	//   B reads
	//   A writes
	//   B writes
}
