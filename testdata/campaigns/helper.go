package campaigns

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

// check runs d for a test, from a file that is no test file.
func check(t *testing.T, d goracle.Declaration) {
	t.Helper()
	goracle.Run(t, d)
}
