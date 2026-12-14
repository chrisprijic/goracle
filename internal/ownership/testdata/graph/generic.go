package graph

type Stack[T any] struct{ items []T }

func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }

func (s *Stack[T]) Pop() T {
	v := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return v
}

func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func Double(n int) int { return n * 2 }

func Triple(n int) int { return n * 3 }

// Doubled passes Double as a value to a generic function.
func Doubled(xs []int) []int { return Map(xs, Double) }

func PushOne() int {
	var s Stack[int]
	s.Push(1)
	return len(s.items)
}
