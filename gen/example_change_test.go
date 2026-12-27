package gen_test

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

func ExampleMap() {
	even := gen.Map(gen.Integer(0, 50), func(n int) int { return 2 * n })
	fmt.Println(gen.SampleSeed(even, 1, 6))
	// Output:
	// [8 10 8 100 22 100]
}

// With an inverse, the generator can also tell which values are its own.
func ExampleMapBack() {
	waits := gen.MapBack(gen.Integer(0, 60),
		func(s int) time.Duration { return time.Duration(s) * time.Second },
		func(d time.Duration) (int, bool) { return int(d / time.Second), true })
	fmt.Println(gen.SampleSeed(waits, 1, 4))

	_, err := waits.TakeBack(90 * time.Second)
	fmt.Println(err)
	// Output:
	// [5s 5s 4s 1m0s]
	// gen.MapBack: the arbitrary it maps cannot take back what its inverse returned (gen.Integer: 90 is outside [0, 60])
}

// Filter suits a condition that most values meet. For a rare one, build the
// value so that it holds, as ExampleMap does for even numbers.
func ExampleFilter() {
	notTen := gen.Filter(gen.Integer(0, 20), func(n int) bool { return n != 10 })
	fmt.Println(gen.SampleSeed(notTen, 1, 8))
	// Output:
	// [1 4 3 20 4 20 13 2]
}

// The second number depends on the first, so a range never ends before it
// starts.
func ExampleChain() {
	ranges := gen.Chain(gen.Integer(0, 100), func(from int) gen.Arbitrary[[2]int] {
		return gen.Map(gen.Integer(from, 100), func(to int) [2]int { return [2]int{from, to} })
	})
	fmt.Println(gen.SampleSeed(ranges, 1, 5))
	// Output:
	// [[9 75] [6 86] [5 65] [100 100] [23 75]]
}

// A part can depend on any earlier one, and there can be as many as an earlier
// one says.
func ExampleDraw() {
	bills := gen.Build(func(d *gen.Draws) string {
		total := gen.Draw(d, gen.Integer(10, 100))
		bill, left := strconv.Itoa(total)+" =", total
		for range gen.Draw(d, gen.Integer(0, 3)) {
			part := gen.Draw(d, gen.Integer(0, left))
			bill += fmt.Sprintf(" %d +", part)
			left -= part
		}
		return bill + " " + strconv.Itoa(left)
	})
	for _, bill := range gen.SampleSeed(bills, 1, 4) {
		fmt.Println(bill)
	}
	// Output:
	// 92 = 22 + 2 + 68
	// 26 = 22 + 4
	// 100 = 1 + 13 + 83 + 3
	// 13 = 13
}

// A dice roll of a game that has its own way to roll. It shrinks to every
// smaller roll.
func ExampleCustom() {
	rolls := gen.Custom(
		func(r *rand.Rand) int { return 1 + max(r.IntN(6), r.IntN(6)) },
		func(n int) iter.Seq[int] {
			return func(yield func(int) bool) {
				for smaller := 1; smaller < n; smaller++ {
					if !yield(smaller) {
						return
					}
				}
			}
		},
		func(n int) bool { return 1 <= n && n <= 6 })
	fmt.Println(gen.SampleSeed(rolls, 1, 10))
	// Output:
	// [4 6 5 5 2 5 5 4 5 6]
}

// The struct says that Port is a uint16, and the override that it is one of
// the ports a server may use.
func ExampleOverride() {
	type server struct {
		Port    uint16
		Secure  bool
		Backlog uint8
	}
	servers := gen.Derive[server](gen.Override[server]("Port", gen.Integer[uint16](1024, 49151)))
	for _, s := range gen.SampleSeed(servers, 1, 3) {
		fmt.Printf("%+v\n", s)
	}
	// Output:
	// {Port:5312 Secure:false Backlog:252}
	// {Port:1036 Secure:false Backlog:86}
	// {Port:1032 Secure:false Backlog:1}
}

// A test that takes a second for each value can only try a few smaller ones.
func ExampleLimitShrink() {
	sizes := gen.LimitShrink(gen.Integer(0, 1000), 3)
	drawn := sizes.Draw(rand.New(rand.NewPCG(1, 0)), 0)
	fmt.Print(drawn.Value(), " may shrink to")
	for smaller := range drawn.Shrinks() {
		fmt.Print(" ", smaller.Value())
	}
	// Output:
	// 89 may shrink to 0 45 67
}

// Integer often draws near its bounds. NoBias stops that.
func ExampleNoBias() {
	near := func(a gen.Arbitrary[int]) (n int) {
		for _, v := range gen.SampleSeed(a, 1, 1000) {
			if v < 10 || v > 999_990 {
				n++
			}
		}
		return n
	}
	numbers := gen.Integer(0, 1_000_000)
	fmt.Println(near(numbers), "of 1000 are near a bound, or", near(gen.NoBias(numbers)), "without bias")
	// Output:
	// 155 of 1000 are near a bound, or 0 without bias
}

// A cache asks a function for what it does not hold. Any function will do, as
// long as it gives the same answer for the same key.
func ExampleFunc() {
	for _, load := range gen.SampleSeed(gen.Func[string](gen.Integer(0, 99)), 1, 3) {
		fmt.Println(load("ann"), load("bob"), load("ann"))
	}
	// Output:
	// 2 71 2
	// 3 2 3
	// 0 0 0
}

func ExampleCompareBooleanFunc() {
	for _, less := range gen.SampleSeed(gen.CompareBooleanFunc[string](), 1, 3) {
		names := []string{"ann", "bob", "cid", "dee"}
		sort.Slice(names, func(i, j int) bool { return less(names[i], names[j]) })
		fmt.Println(names)
	}
	// Output:
	// [cid bob dee ann]
	// [cid ann dee bob]
	// [bob cid ann dee]
}

// A sensor sends readings for as long as the program listens.
func ExampleInfiniteStream() {
	for _, readings := range gen.SampleSeed(gen.InfiniteStream(gen.Integer(18, 25)), 1, 2) {
		sum := 0
		for r := range readings {
			fmt.Print(r, " ")
			if sum += r; sum > 100 {
				break
			}
		}
		fmt.Println("make", sum)
	}
	// Output:
	// 21 25 23 24 21 make 114
	// 18 23 20 22 23 make 106
}

// Sample picks a random seed, for a look at what a generator draws. Use
// SampleSeed for the same values each time.
func ExampleSample() {
	fmt.Println(len(gen.Sample(gen.Integer(0, 99), 5)), "numbers")
	// Output:
	// 5 numbers
}

// Statistics picks a random seed too, so the shares of most generators differ a
// little from run to run.
func ExampleStatistics() {
	parity := func(n int) string { return []string{"even", "odd"}[n%2] }
	if err := gen.Statistics(os.Stdout, gen.Constant(4), parity, 1000); err != nil {
		fmt.Println(err)
	}
	// Output:
	// even..100.00%
}
