package goracle

import (
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// rerunnable adds to err the command that reruns exactly the unit t, and
// its Saved line.
func (col *collection) rerunnable(t *testing.T, err error, saved string) error {
	return fmt.Errorf("%w\n%s\n%s", err, evidence.NewCommand(nil, evidence.Pattern(t.Name()), col.file).Lines("Rerun"), saved)
}
