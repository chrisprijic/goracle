package campaigns

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

// check runs d in a subtest, from a file that is no test file.
func check(t *testing.T, d goracle.Declaration) {
	t.Run("inner", func(t *testing.T) { goracle.Run(t, d) })
}
