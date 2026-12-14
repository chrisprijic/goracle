// An open reader sees one whole entry across a replacement.
//
//	store.Put("k", old)
//	store.Put("k", next) // → the next lookup reads next
package reuse

import (
	"bytes"
	"io"
	"os"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type replacement struct {
	Before, After string
}

type publishedEntry struct {
	Whole, Found bool
	Value        string
}

func TestStorePublication(t *testing.T) {
	p := g.Property[replacement, publishedEntry]{
		ID:   "store-publication",
		Owns: []string{"store.go#Store.Put", "store.go#Store.Get"},
		Law: g.Law{
			Name:      "whole entry",
			Statement: "An in-flight read cannot combine two versions. A new lookup sees the complete replacement.",
			Authority: "Store.Put and docs/reuse.md",
			Limits:    "One process, one key, a read interrupted one byte before the end of its first version.",
		},
		Cases: []g.Case[replacement]{
			{Name: "shorter", History: replacement{"long-value", "x"}},
			{Name: "longer", History: replacement{"a", "replacement"}},
			{Name: "binary", History: replacement{"a\x00b", "c\x00d"}},
		},
		Seeds: []uint64{17}, Runs: 12,
		Generate: func(t *g.Tape) replacement {
			return replacement{string(bytes.Repeat([]byte{'a'}, 1+t.Intn(64))), string(bytes.Repeat([]byte{'b'}, t.Intn(64)))}
		},
		Model: func(h replacement) g.Trace[publishedEntry] {
			return g.Trace[publishedEntry]{{Checkpoint: "replace", Value: publishedEntry{Whole: true, Found: true, Value: h.After}}}
		},
		Driver:       publicationDriver(t),
		Calibrations: []g.Calibration[replacement, publishedEntry]{{Name: "torn read", Case: "longer", Law: "whole entry", Corrupt: func(t g.Trace[publishedEntry]) g.Trace[publishedEntry] { t[0].Value.Whole = false; return t }}},
	}
	p.Run(t)
}

func publicationDriver(t *testing.T) func(replacement, *g.Recorder[publishedEntry]) error {
	t.Helper()
	t.Setenv(CacheEnv, t.TempDir())
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := s.file(digest("k"))
	return func(h replacement, r *g.Recorder[publishedEntry]) error {
		if err := s.Put("k", []byte(h.Before)); err != nil {
			return err
		}
		old, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		reader, err := os.Open(file)
		if err != nil {
			return err
		}
		defer reader.Close()
		prefix := make([]byte, len(old)-1)
		if _, err := io.ReadFull(reader, prefix); err != nil {
			return err
		}
		if err := s.Put("k", []byte(h.After)); err != nil {
			return err
		}
		suffix, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		next, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		read := append(prefix, suffix...)
		value, found := s.Get("k")
		r.Observe("replace", publishedEntry{Whole: bytes.Equal(read, old) || bytes.Equal(read, next), Found: found, Value: string(value)})
		return nil
	}
}
