package gen_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// step moves an order from one stage to the next. "note" leaves it there.
type step string

var stages = map[step]map[string]string{
	"note":    {"cart": "cart", "paid": "paid", "shipped": "shipped", "delivered": "delivered"},
	"pay":     {"cart": "paid"},
	"cancel":  {"cart": "cancelled", "paid": "cancelled"},
	"ship":    {"paid": "shipped"},
	"deliver": {"shipped": "delivered"},
	"return":  {"delivered": "returned"},
}

func (s step) Check(stage string) bool { return stages[s][stage] != "" }
func (s step) Run(stage string) string { return stages[s][stage] }

// moves draws any step, whatever the stage.
var moves = gen.Map(steps, func(s step) movement { return s })

var steps = gen.ConstantFrom[step]("note", "pay", "cancel", "ship", "deliver", "return")

// orders draws from one part for each step.
func orders(max int) gen.Arbitrary[[]movement] {
	return gen.Commands("cart", max, gen.Constant[step]("note"), gen.Constant[step]("pay"), gen.Constant[step]("cancel"),
		gen.Constant[step]("ship"), gen.Constant[step]("deliver"), gen.Constant[step]("return"))
}

type (
	command  = gen.Command[int]
	movement = gen.Command[string]
)

// shrinksTo shrinks the first failing draw of each of 200 seeds, checks that
// the path taken replays, and counts the sequences where shrinking ends.
func shrinksTo[M any](t *testing.T, a gen.Arbitrary[[]gen.Command[M]], fails func([]gen.Command[M]) bool) map[string]int {
	t.Helper()
	ends := map[string]int{}
	for seed := range uint64(200) {
		for i := 0; ; i++ {
			if i == 10_000 {
				t.Fatalf("no draw of seed %d fails", seed)
			}
			tree := a.Draw(stream(seed, i), i)
			if !fails(tree.Value()) {
				continue
			}
			got, path := shrink(tree, fails)
			ends[fmt.Sprint(got.Value())]++
			if again, ok := replay(a.Draw(stream(seed, i), i), path); !ok || !slices.Equal(again.Value(), got.Value()) {
				t.Errorf("seed %d, draw %d: path %v does not replay", seed, i, path)
			}
			break
		}
	}
	return ends
}

// A fault that needs three steps shrinks to those three from every draw.
func TestCommandsShrinkAPlantedFaultToTheSmallestSequence(t *testing.T) {
	delivered := func(order []movement) bool { return slices.Contains(order, movement(step("deliver"))) }
	if ends := shrinksTo(t, orders(20), delivered); ends["[pay ship deliver]"] != 200 {
		t.Errorf("orders shrank to %v", ends)
	}
}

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

// miscounts runs steps on a real budget, as a Driver would, and reports
// whether it ever differs from the model.
func miscounts(steps []command) bool {
	left, real := 0, &budget{}
	for _, s := range steps {
		switch s := s.(type) {
		case deposit:
			real.deposit(s.Amount)
		case withdraw:
			real.withdraw(s.Amount)
		}
		if left = s.Run(left); real.left != left {
			return true
		}
	}
	return false
}

// Shrinking changes one step at a time. The budget's fault needs two
// withdrawals, and when each has a deposit of its own, only a larger first
// deposit could spare the second. Every other sequence reaches the smallest.
func TestCommandsShrinkOneStepAtATime(t *testing.T) {
	ends := shrinksTo(t, budgetSteps(20), miscounts)
	smallest, stuck := ends["[deposit(2) withdraw(1) withdraw(1)]"], ends["[deposit(1) withdraw(1) deposit(1) withdraw(1)]"]
	if smallest < 150 || smallest+stuck != 200 {
		t.Errorf("budgets shrank to %v", ends)
	}
}

// A return needs four steps in the right order, and a cancellation ends one
// order in two at each of the first two. Independent steps almost never get
// there.
func TestCommandsReachDeepStates(t *testing.T) {
	reached := func(a gen.Arbitrary[[]movement]) int {
		n := 0
		for i := range 1000 {
			order := a.Draw(stream(1, i), i).Value()
			if legal(order, "cart") && slices.Contains(order, movement(step("return"))) {
				n++
			}
		}
		return n
	}
	if n := reached(orders(20)); n < 100 {
		t.Errorf("%d of 1000 orders reach a return", n)
	}
	if n := reached(gen.Commands("cart", 20, steps)); n < 100 {
		t.Errorf("%d of 1000 orders reach a return when one part draws every step", n)
	}
	if n := reached(gen.Slice(moves, 0, 20)); n > 10 {
		t.Errorf("%d of 1000 independent orders reach a return, so this test shows nothing", n)
	}
}

func legal[M any](cmds []gen.Command[M], state M) bool {
	for _, c := range cmds {
		if !c.Check(state) {
			return false
		}
		state = c.Run(state)
	}
	return true
}

// A kind of command that fits the state only now and then still gets its
// share of the steps.
func TestCommandsRetryACommandThatDoesNotFit(t *testing.T) {
	tight := gen.Commands(0, 10, gen.StructOf[deposit](gen.Integer(1, 10)), gen.StructOf[withdraw](gen.Integer(1, 100)))
	withdrawals, total := 0, 0
	for i := range 1000 {
		for _, c := range tight.Draw(stream(1, i), i).Value() {
			total++
			if _, ok := c.(withdraw); ok {
				withdrawals++
			}
		}
	}
	if 4*withdrawals < total {
		t.Errorf("%d of %d steps are withdrawals", withdrawals, total)
	}
}

// Along every shrink walk, each sequence is legal and no longer than the one
// before, and the arbitrary takes it back.
func TestCommandsStayLegal(t *testing.T) {
	budgets := budgetSteps(8)
	for i := range 300 {
		tree := budgets.Draw(stream(4, i), i)
		if len(tree.Value()) > 8 || !legal(tree.Value(), 0) {
			t.Fatalf("draw %d is %v", i, tree.Value())
		}
		for turn := 0; ; turn++ {
			var next []gen.Tree[[]command]
			for c := range tree.Shrinks() {
				if len(c.Value()) > len(tree.Value()) || !legal(c.Value(), 0) {
					t.Fatalf("draw %d: %v shrinks to %v", i, tree.Value(), c.Value())
				}
				mustBack(t, budgets, c.Value())
				next = append(next, c)
			}
			if len(next) == 0 {
				break
			}
			tree = next[(i+turn)*7%len(next)]
		}
	}
}

// Spans go first, then each step shrinks. Either way, the later steps that
// no longer fit go too, and the others stay.
func TestCommandsDropTheStepsThatNoLongerFit(t *testing.T) {
	tree := mustBack(t, budgetSteps(5), []command{deposit{3}, withdraw{3}, deposit{2}})
	var got []string
	for _, v := range children(tree) {
		got = append(got, fmt.Sprint(v))
	}
	want := []string{
		"[]",
		"[deposit(2)]", // the withdrawal had nothing left to take
		"[deposit(3) deposit(2)]",
		"[deposit(3) withdraw(3)]",
		"[deposit(1) deposit(2)]",
		"[deposit(2) deposit(2)]",
		"[deposit(3) withdraw(1) deposit(2)]",
		"[deposit(3) withdraw(2) deposit(2)]",
		"[deposit(3) withdraw(3) deposit(1)]",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// A note would shrink to a payment, but the order is paid already.
	paid := gen.Commands("cart", 2, gen.ConstantFrom[step]("pay", "note"))
	if got := fmt.Sprint(children(mustBack(t, paid, []movement{step("pay"), step("note")}))); got != "[[] [note] [pay]]" {
		t.Errorf("a paid order with a note shrinks to %s", got)
	}
}

// Shrinking needs no way back: the steps after a deleted one stay even when
// their part cannot take them back.
func TestCommandsKeepStepsThatCannotBeTakenBack(t *testing.T) {
	deposits := gen.Commands(0, 5, gen.Map(gen.Integer(1, 9), func(n int) deposit { return deposit{n} }))
	two := func(v []command) bool { return len(v) >= 2 }
	tree, _ := failing(t, deposits, func(v []command) bool { return len(v) == 5 })
	if got, _ := shrink(tree, two); !slices.Equal(got.Value(), []command{deposit{1}, deposit{1}}) {
		t.Errorf("%v shrank to %v", tree.Value(), got.Value())
	}
}

// Every draw can be taken back, and the tree rebuilt from it shrinks to the
// same values in the same order.
func TestCommandsTakeBackEveryDraw(t *testing.T) {
	budgets := budgetSteps(8)
	for i := range 1000 {
		drawn := budgets.Draw(stream(3, i), i)
		got, want := children(mustBack(t, budgets, drawn.Value())), children(drawn)
		if !slices.EqualFunc(got, want, slices.Equal[[]command]) {
			t.Fatalf("draw %d, %v: shrinks to %v once taken back, not %v", i, drawn.Value(), got, want)
		}
	}
	if v := mustBack(t, budgets, nil).Value(); v != nil {
		t.Errorf("nil comes back as %v", v)
	}
}

func TestCommandsTakeBackSaysWhereAndWhy(t *testing.T) {
	for _, c := range []struct {
		value []command
		want  string
	}{
		{[]command{deposit{5}, withdraw{3}, withdraw{3}}, "gen.Commands at [2]: Check refuses gen_test.withdraw after the commands before it"},
		{[]command{deposit{5}, deposit{101}}, "gen.Commands at [1]: no part takes the value back (part 0: gen.Integer at Amount: 101 is outside [1, 100]; part 1: gen.Commands: the value is gen_test.deposit, not gen_test.withdraw)"},
		{[]command{nil}, "gen.Commands at [0]: no part takes the value back (part 0: gen.Commands: the value is <nil>, not gen_test.deposit; part 1: gen.Commands: the value is <nil>, not gen_test.withdraw)"},
		{[]command{deposit{1}, deposit{1}, deposit{1}, deposit{1}}, "gen.Commands: length 4 is outside [0, 3]"},
	} {
		if _, err := budgetSteps(3).TakeBack(c.value); err == nil || err.Error() != c.want {
			t.Errorf("take back %v: got %v, want %s", c.value, err, c.want)
		}
	}
}

func TestCommandsRejectInvalidParts(t *testing.T) {
	deposits := gen.StructOf[deposit](gen.Integer(1, 9))
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.Commands(0, 5) }, "gen.Commands: no parts"},
		{func() { gen.Commands(0, -1, deposits) }, "gen.Commands: length range [0, -1] is empty or negative"},
		{func() { gen.Commands(0, 5, deposits, nil) }, "gen.Commands: part 1 is nil or the zero Arbitrary"},
		{func() { gen.Commands(0, 5, gen.Arbitrary[deposit]{}) }, "gen.Commands: part 0 is nil or the zero Arbitrary"},
		{func() { gen.Commands(0, 5, deposits, gen.Integer(1, 9)) }, "gen.Commands: part 1 draws int, which is not a gen.Command[int]"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}
