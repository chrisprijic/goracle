package goracle

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// tokenVersion is the version of the tokens this runner saves and reads.
const tokenVersion = 2

// token is a saved history: GORACLE_REPLAY holds its JSON in unpadded
// base64url. It names the one unit it replays by test, file, property and
// raw unit name, and holds the history as its data encoding.
type token struct {
	Version  int
	Test     string
	File     string
	Property string
	Unit     string
	// Seed and Path place a campaign's history in its stream. A case or a
	// fixed history has neither.
	Seed *uint64 `json:",omitempty"`
	Path string  `json:",omitempty"`
	// History is the encoding data.EncodeTyped gives.
	History json.RawMessage
	// Enters are the states the history owes: a fixed history's own, or a
	// construction's for one of its bases.
	Enters []string `json:",omitempty"`
	// Origin is "case <label>", "fixed <name>", "constructed <name>" or
	// "generated".
	Origin string
}

// readToken decodes a GORACLE_REPLAY value.
func readToken(s string) (*token, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var tok token
	if err := json.Unmarshal(b, &tok); err != nil {
		return nil, err
	}
	switch {
	case tok.Version < tokenVersion:
		return nil, fmt.Errorf("token version %d predates exact history encoding; replay with SEED and PATH", tok.Version)
	case tok.Version > tokenVersion:
		return nil, fmt.Errorf("token version %d is newer than this goracle, which reads version %d", tok.Version, tokenVersion)
	}
	return &tok, nil
}

// saved is the Saved line that replays history h of the unit t through
// tok, or why it cannot. A history is saved only when its encoding decodes
// to a value that encodes to the same bytes, so the token replays exactly
// the history that failed.
func (p *property[H, P, E]) saved(col *collection, t *testing.T, h H, tok token) string {
	b, err := data.EncodeTyped(h)
	if err == nil {
		var back H
		if err = data.Decode(b, &back); err == nil {
			var again []byte
			if again, err = data.EncodeTyped(back); err == nil && !bytes.Equal(again, b) {
				err = errors.New("its history decodes to another value")
			}
		}
	}
	if err != nil {
		instead := "rerun with the Rerun line"
		if tok.Path != "" {
			instead = "replay with the Replay line"
		}
		return fmt.Sprintf("no saved token: %v; %s", err, instead)
	}
	tok.Version, tok.Test, tok.File, tok.Property, tok.History = tokenVersion, col.t.Name(), col.file, p.spec.ID, b
	j, _ := json.Marshal(tok)
	env := []setting{{name: string(protocol.Replay), value: base64.RawURLEncoding.EncodeToString(j)}}
	return newCommand(env, pattern(t.Name()), col.file).lines("Saved")
}

// replaySaved judges once the history that s saved for this unit, with
// the states s owes, and never shrinks it.
func (p *property[H, P, E]) replaySaved(u *unitState, s *token) error {
	var h H
	if err := data.Decode(s.History, &h); err != nil {
		return fmt.Errorf("%s: %s: the history of %s does not decode: %w", p.spec.ID, s.Unit, protocol.Replay, err)
	}
	source, name, _ := strings.Cut(s.Origin, " ")
	d := draw[H]{sample: sample[H]{value: h, data: true}, enters: s.Enters, what: fmt.Sprintf("%s history %q", source, name)}
	if _, _, err := p.try(u, d); err != nil {
		return fmt.Errorf("%s: %s failed on its saved history.\nCounterexample: %s\n%w", p.spec.ID, s.Unit, d.text(), err)
	}
	return nil
}
