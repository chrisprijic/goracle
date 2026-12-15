package evidence

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// TokenVersion is the version of the tokens goracle saves and reads.
const TokenVersion = 2

// Token is a saved history: GORACLE_REPLAY holds its JSON in unpadded
// base64url. It names the one unit it replays by test, file, property and
// raw unit name, and holds the history as its data encoding.
type Token struct {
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
	// construction's for one of its bases. It is written even when empty,
	// so an empty list reads back as one.
	Enters []string
	// Origin is "case <label>", "fixed <name>", "constructed <name>" or
	// "generated".
	Origin string
}

// Encode is t as GORACLE_REPLAY holds it.
func (t Token) Encode() (string, error) {
	var b bytes.Buffer
	w := json.NewEncoder(&b)
	w.SetEscapeHTML(false)
	if err := w.Encode(t); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

// ParseToken decodes a GORACLE_REPLAY value of the version goracle reads.
func ParseToken(s string) (Token, error) {
	var t Token
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, err
	}
	switch {
	case t.Version < TokenVersion:
		return t, fmt.Errorf("token version %d predates exact history encoding; replay with SEED and PATH", t.Version)
	case t.Version > TokenVersion:
		return t, fmt.Errorf("token version %d is newer than this goracle, which reads version %d", t.Version, TokenVersion)
	}
	return t, nil
}
