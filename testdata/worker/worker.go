package worker

func Total(xs []int) int {
	total := 0
	for i := 0; i < len(xs); i++ {
		total += xs[i]
	}
	return total
}

func Drain(n int) int {
	for n > 0 {
		n--
	}
	return n
}

func Spawn(n int) int {
	done := make(chan int)
	go func() { done <- Drain(n) }()
	return <-done
}
