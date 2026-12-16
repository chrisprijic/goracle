package collect

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

// TestOther calls Run from a second test file.
func TestOther(t *testing.T) {
	goracle.Run(t, property("other", goracle.Enumerated[int]{Cases: []int{1}}))
}
