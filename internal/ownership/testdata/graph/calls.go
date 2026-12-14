package graph

// Entry reaches Helper directly, Leaf through Helper in another file, and
// Nested through a closure it never calls.
func Entry(n int) int {
	_ = func() int { return Nested(n) }
	return Helper(n) + 1
}

func Nested(n int) int { return n * 2 }

func Unrelated(n int) int { return n - 1 }

// Ping and Pong recurse into each other.
func Ping(n int) int {
	if n <= 0 {
		return 0
	}
	return Pong(n - 1)
}

func Pong(n int) int { return Ping(n - 1) }

func init() { registry["entry"] = Entry }

func init() { registry["leaf"] = Leaf }
