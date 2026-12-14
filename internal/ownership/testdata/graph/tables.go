package graph

// ops is a table of functions; Apply reads it and so owns what it holds.
var ops = map[string]func(int) int{
	"inc": Inc,
	"neg": func(n int) int { return -Dec(n) },
}

func Inc(n int) int { return n + 1 }

func Dec(n int) int { return n - 1 }

func Orphan(n int) int { return n }

func Apply(name string, n int) int { return ops[name](n) }

// Alias names a function through a variable, and Impl through a type alias.
var Alias = Inc

type Impl struct{}

func (Impl) Do() int { return 1 }

type Same = Impl

func CallAlias() int { return Alias(1) + Same{}.Do() }
