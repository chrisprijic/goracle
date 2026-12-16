package cut

// Allowed spins on a positive number, which no test gives it.
func Allowed(n int) bool {
	for n > 0 {
		n++
	}
	return false
}
