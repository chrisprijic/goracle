package collect

import (
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

// TestOther calls Run from a second test file.
func TestOther(t *testing.T) {
	goracle.Run(t, property("other", goracle.Enumerated[int]{Cases: []int{1}}))
}
