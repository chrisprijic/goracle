package meter

func Sum(n int) int {
	if n == 0 {
		return 0
	}
	for i := 0; i < 4; i++ {
		burn()
	}
	return n
}

func burn() {}

func Stop(n int) int {
	for n > 0 {
		n--
	}
	return n
}
