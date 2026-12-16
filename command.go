package goracle

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// rerunnable adds to err the command that reruns exactly the unit t, and
// its Saved line.
func (col *collection) rerunnable(t *testing.T, err error, saved string) error {
	return fmt.Errorf("%w\n%s\n%s", err, col.rerun(t), saved)
}

// rerun is the line that runs exactly the unit t again, as many histories
// as it ran. goracle replay announces no prefix for it, so it sets the
// multiplier under the prefix the Config reads then.
func (col *collection) rerun(t *testing.T) string {
	var env []evidence.Setting
	if col.config.multiplier > 1 {
		env = []evidence.Setting{{Name: col.prefix + "_" + string(protocol.RunsMultiplier), Value: strconv.Itoa(col.config.multiplier)}}
	}
	return evidence.NewCommand(env, evidence.Pattern(t.Name()), col.file).Lines("Rerun")
}
