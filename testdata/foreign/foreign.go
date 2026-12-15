package foreign

// Drain counts n down to zero and returns what is left.
func Drain(n int) int {
	for n > 0 {
		n--
	}
	return n
}
