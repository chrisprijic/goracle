package graph

func Helper(n int) int { return Leaf(n) }

func Leaf(n int) int { return n + limit }

// limit is package data that Leaf reads, derived from another constant.
var limit = base * 2

const base = 5

var registry = map[string]func(int) int{}

// The sites of the shared value are filed under low.
var low, high = split(3)

// second repeats the value above it, so its sites are filed under first.
const (
	first = iota + 1
	second
)

// Each blank constant is filed under the name that repeats it.
const (
	_ = iota + 10
	ten
)

const (
	_ = iota + 20
	twenty
)

func split(n int) (int, int) { return 0, n }
