package goracle

import (
	"crypto/sha256"
	"hash"

	"github.com/chrisprijic/goracle/internal/data"
)

// digest is the hash a unit's evidence keeps of what it observed. Upstream
// hashes each observation's checkpoint and rendering in order
// (oracle-gaps/capture-setup.mjs lines 1110 to 1116). Here each history adds
// the byte H, then each observation the byte O and its frame: checkpoint,
// type name and encoding, each length-prefixed. So moving, splitting or
// retyping an observation, or moving one across a history boundary, changes
// the sum. Frames hold type names, so two function-local types of one name
// hash alike.
type digest struct{ sum hash.Hash }

func newDigest() *digest { return &digest{sum: sha256.New()} }

// history adds one history's trace.
func (d *digest) history(tr Trace) error {
	d.sum.Write([]byte{'H'})
	for _, o := range tr {
		frame, err := data.Frame(o.Checkpoint, o.Value)
		if err != nil {
			return err
		}
		d.sum.Write([]byte{'O'})
		d.sum.Write(frame)
	}
	return nil
}
