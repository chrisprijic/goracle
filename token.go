package goracle

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// maxToken bounds a GORACLE_REPLAY value. Linux takes at most 128 KiB for
// one environment string, and a Saved line must run on every platform.
const maxToken = 120 << 10

// saved is the Saved line that replays history h of the unit t through
// tok, or why it cannot. A token is saved only when it replays exactly the
// history that failed, in exactly the unit it names: the history shares no
// pointer or map, its encoding decodes to a value that encodes to the same
// bytes, the whole token reads back as written, and it fits in a command
// line.
func (p *property[H, P, E]) saved(col *collection, t *testing.T, h H, tok evidence.Token) string {
	none := func(err error) string {
		instead := "rerun with the Rerun line"
		if tok.Path != "" {
			instead = "replay with the Replay line"
		}
		return fmt.Sprintf("no saved token: %v; %s", err, instead)
	}
	b, err := data.EncodeTyped(h)
	if err != nil {
		return none(err)
	}
	if data.Shares(h) {
		return none(errors.New("it reaches one pointer or map twice, and a token would split it in two"))
	}
	var back H
	if err := data.Decode(b, &back); err != nil {
		return none(err)
	}
	if again, err := data.EncodeTyped(back); err != nil || !bytes.Equal(again, b) {
		return none(cmp.Or(err, errors.New("its history decodes to another value")))
	}
	tok.Version, tok.Test, tok.File, tok.Property, tok.History = evidence.TokenVersion, col.t.Name(), col.file, p.spec.ID, b
	value, err := tok.Encode()
	if err != nil {
		return none(err)
	}
	if len(value) > maxToken {
		return none(fmt.Errorf("its token takes %d bytes, more than the %d a command line can carry", len(value), maxToken))
	}
	if read, err := evidence.ParseToken(value); err != nil || !reflect.DeepEqual(read, tok) {
		return none(cmp.Or(err, errors.New("its token reads back as another token")))
	}
	env := []evidence.Setting{{Name: string(protocol.Replay), Value: value}}
	// A token names no prefix, so the line names one that goracle replay
	// cannot assume.
	var flags []string
	if p := col.config.prefix.String(); p != protocol.DefaultPrefix {
		flags = []string{"--env-prefix", p}
	}
	return evidence.NewCommand(env, evidence.Pattern(t.Name()), col.file, flags...).Lines("Saved")
}

// replaySaved judges once the history that s saved for this unit, with
// the states s owes, and never shrinks it.
func (p *property[H, P, E]) replaySaved(u *unitState, s *evidence.Token) error {
	u.seed, u.path = s.Seed, s.Path
	var h H
	if err := data.Decode(s.History, &h); err != nil {
		return fmt.Errorf("%s: %s: the history of %s does not decode: %w", p.spec.ID, s.Unit, protocol.Replay, err)
	}
	source, name, _ := strings.Cut(s.Origin, " ")
	d := draw[H]{sample: sample[H]{value: h, data: true}, enters: s.Enters, what: fmt.Sprintf("%s history %q", source, name)}
	if _, k, err := p.try(u, d); err != nil {
		u.accept(k, err)
		return fmt.Errorf("%s: %s failed on its saved history.\nCounterexample: %s\n%w", p.spec.ID, s.Unit, d.text(), err)
	}
	return nil
}
