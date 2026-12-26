package goracle

import (
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/meter"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// failure is a failed campaign unit: its decisive failure and how the
// shrink reached it.
type failure[H any] struct {
	// at is the position of the first failing history, and path the
	// decisive one's path.
	at   int
	path string
	// last is the decisive history, and err its failure.
	last draw[H]
	err  error
	// shrinks counts the accepted reductions, and original is the first
	// failure when there are any.
	shrinks  int
	original error
	// rejected are the first three reductions that failed another way, in
	// attempt order, and more counts the rest, so a long walk cannot bury
	// the failure.
	rejected []error
	more     int
	// broken is the panic that ended the walk, if one did.
	broken error
	// seed is the Replay line's SEED, and note the drawn-base note.
	seed uint64
	note string
}

// shrink walks from the unit's first failure, which first holds and whose
// kind is k, as upstream's predicate does: it takes the first shrink child
// that fails with kind k and repeats from there. A child that passes adds
// nothing, and one that fails another way is kept as a rejected reduction.
// The walk stops when no child fails with kind k, when half the unit's
// Timeout has passed, when the work limit has cut the unit, or when the
// tree panics, which keeps the last accepted failure. Every run after a
// cut is cut too, so a child would fail only by the cut, and the Replay
// line would select a history that never passed the limit. In a mutant's
// run the walk does not start.
// It checks the time before it starts each tree's
// children, before it judges a child and before it asks for the next one,
// and it discards an attempt that ends past the deadline, whatever the
// attempt returned. It returns the report of the failure it keeps. The unit
// holds that report as text, so a Timeout cannot lose the failure and the
// deadline's notice runs no method of an error. The text is rendered when
// the walk starts and ends, and when the failure or one of the three
// rejected reductions it lists changes, not for each rejection it only
// counts, since a long walk counts thousands. An accepted failure is
// rendered once the tree's iterator has returned, so its text may need a
// lock the iterator holds while it yields.
func (c *campaigns[H, P, E]) shrink(u *unitState, first failure[H], k kind, report func(failure[H]) error) (reported error) {
	f := first
	hold := func() {
		u.accept(k, f.err)
		reported = report(f)
		u.find(reported.Error())
	}
	defer func() {
		if v := recover(); v != nil {
			f.broken = &PanicError{Phase: "shrink", Value: v, Stack: debug.Stack()}
		}
		hold()
	}()
	hold()
	spent := func() bool {
		return c.col.config.firstFailure || u.expired() || meter.Cut() || u.timeout > 0 && !time.Now().Before(u.deadline.Add(-u.timeout/2))
	}
	for tree := f.last.tree; !spent(); {
		j, accepted := 0, false
		for child := range tree.Shrinks() {
			if spent() {
				break
			}
			s, err := sampleOf(child.Value())
			d := draw[H]{sample: s, tree: child}
			path := f.path + ":" + strconv.Itoa(j)
			ck := kindSetup
			if err == nil {
				_, ck, err = c.try(u, d)
			}
			if u.expired() {
				break
			}
			switch {
			case err == nil:
			case ck == k:
				f.last, f.err, f.path, f.original = d, err, path, first.err
				f.shrinks++
				tree, accepted = child, true
			case len(f.rejected) < 3:
				f.rejected = append(f.rejected, err)
				hold()
			default:
				f.more++
			}
			if accepted || spent() {
				break
			}
			j++
		}
		if !accepted {
			break
		}
		hold()
	}
	return reported
}

// replayLine prints, on demand, the Replay line of the history at path in
// the stream of the random unit of this unit's name, at seed.
func (c *campaigns[H, P, E]) replayLine(t *testing.T, name string, seed uint64, path string) func() string {
	return func() string {
		r, prefix := replayOf(t, name, seed, path), c.col.config.prefix
		env := []evidence.Setting{
			{Name: prefix.Name(protocol.Seed), Value: strconv.FormatUint(r.Seed, 10)},
			{Name: prefix.Name(protocol.Path), Value: r.Path},
			{Name: prefix.Name(protocol.Property), Value: c.spec.ID, Quote: true},
			{Name: prefix.Name(protocol.Unit), Value: r.Unit, Quote: true},
		}
		return evidence.NewCommand(env, evidence.Pattern(r.Test), c.col.file).Lines("Replay")
	}
}

// replayOf is what the Replay line of the history at path in name's
// stream of seed selects: name's random unit, beside the unit t runs.
func replayOf(t *testing.T, name string, seed uint64, path string) evidence.Replay {
	unit := "random seed: " + name
	return evidence.Replay{Test: t.Name()[:strings.LastIndexByte(t.Name(), '/')+1] + final(unit), Unit: unit, Seed: seed, Path: path}
}

// report is f as the unit's failure, in the order upstream prints it: the
// decisive failure and its history, the first failure when a shrink
// replaced it, the rejected reductions, the drawn-base note, the panic
// that ended the walk, then a Rerun line for a fixed-seed unit, the Replay
// line and the Saved line. A random unit has no Rerun line, because a rerun
// draws other histories. The unit u keeps what the Replay line selects.
func (c *campaigns[H, P, E]) report(t *testing.T, u *unitState, raw, name string, fixed bool, f failure[H]) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s failed at path %s", c.spec.ID, raw, f.path)
	if f.shrinks > 0 {
		fmt.Fprintf(&b, ", shrunk %d time(s) from history %d", f.shrinks, f.at)
	}
	fmt.Fprintf(&b, ".\nCounterexample: %s\n", f.last.text())
	head := b.String()
	b.Reset()
	if f.original != nil {
		fmt.Fprintf(&b, "\nOriginal failure: %v", f.original)
	}
	for i, err := range f.rejected {
		fmt.Fprintf(&b, "\nRejected reduction %d: %v", i+1, err)
	}
	if f.more > 0 {
		fmt.Fprintf(&b, "\nAnd %d more rejected reduction(s).", f.more)
	}
	if f.note != "" {
		fmt.Fprintf(&b, "\n%s", f.note)
	}
	if f.broken != nil {
		fmt.Fprintf(&b, "\nGeneration diagnostic: the shrink stopped at the history above: %v", f.broken)
	}
	if fixed {
		fmt.Fprintf(&b, "\n%s", c.col.rerun(t))
	}
	r := replayOf(t, name, f.seed, f.path)
	u.replay = &r
	fmt.Fprintf(&b, "\n%s", c.replayLine(t, name, f.seed, f.path)())
	origin := "generated"
	if name != origin {
		origin = "constructed " + name
	}
	fmt.Fprintf(&b, "\n%s", c.saved(c.col, t, f.last.value, evidence.Token{Unit: raw, Seed: &f.seed, Path: f.path, Enters: f.last.enters, Origin: origin}))
	return fmt.Errorf("%s%w%s", head, f.err, b.String())
}
