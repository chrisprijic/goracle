package flaky

import "runtime"

func Allowed(n int) bool { return n > 0 }

// Line returns its own line, which moves when the file is instrumented.
func Line() int {
	_, _, line, _ := runtime.Caller(0)
	return line
}
