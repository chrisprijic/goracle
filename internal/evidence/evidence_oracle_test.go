// This oracle owns the evidence a test process hands the gap and
// bug-search runners: the records it writes to ORACLE_EVIDENCE_DIR and the
// replay tokens they carry. It owns evidence.go#Record.Write,
// evidence.go#Read, evidence.go#Witness.Token and evidence.go#Decode.
//
//	r.Write(dir)                      // → one complete record-*.json, by rename
//	os.WriteFile("record-7.partial")  // a write still in flight
//	evidence.Read(dir)                // → {r.Test: r}, field for field, never the partial file
//	evidence.Decode(w.Token())        // → w
//	evidence.Decode(w.Token() + "=")  // → error: the token is unpadded base64url
//
// Why can a reader running beside many writers never see half a record?
// Write encodes into a file whose name does not end in .json and renames it
// only once it is closed, and Read reads only names that end in .json.
//
// Three parts decide what a runner sees. The writer encodes each record as
// JSON. The directory holds complete records and anything else. The reader
// filters by suffix and decodes, so nil and empty lists, large seeds and any
// text come back as written.
//
// The laws, from docs/bug-search.md, Evidence contract, and
// docs/reference.md, Replay and fuzzing: record transport (Read returns
// exactly the records Write wrote, keyed by test, and nothing else in the
// directory, even while writers run) and replay token (Decode returns
// exactly the witness a token was made from, and refuses a token that is
// not one, or whose witness names no test). Upstream capture-records has the
// same fidelity law for its append log. Its byte-chunk and descriptor
// sub-laws read Node streams and have no Go counterpart.
//
// The model is the history itself: the records drawn and the witnesses
// drawn, minus what a stray file or a damaged token must not give. The
// driver writes and reads a real directory, once sequentially and once with
// one writer goroutine per record racing a reader, and decodes every token.
//
// Limits: valid UTF-8 text and compact JSON histories without HTML
// characters, since encoding/json rewrites the others. Duplicate tests and
// malformed .json files are not drawn, since docs name no outcome for them.
package evidence_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

type stray struct {
	Name string // never ends in .json
	Test string // the test of the valid record it holds
}

type token struct {
	Witness evidence.Witness
	Damage  string // "", "truncate", "bang" or "pad"
}

type transport struct {
	Records []evidence.Record
	Strays  []stray
	Tokens  []token
}

type outcome struct {
	Records []evidence.Record   `json:",omitempty"`
	Tokens  []*evidence.Witness `json:",omitempty"` // nil where Decode refused
	Error   string              `json:",omitempty"`
}

var (
	words     = []string{"run", "a b", "x/y", "é", "<&>", `q"t`, "line\nbreak", ""}
	routes    = []evidence.Route{evidence.Case, evidence.FixedHistory, evidence.FixedSeed, evidence.RandomSeed, evidence.Calibration}
	seeds     = []uint64{0, 7, 1<<53 + 1, math.MaxUint64}
	histories = []string{`{"a":1}`, `[1,2,3]`, `"s"`, `0`, `true`, `{"n":[{"x":"y"}]}`}
)

func word(t *goracle.Tape) string { return words[t.Intn(len(words))] }

// shape draws nil, an empty value or a filled one.
func shape[T any](t *goracle.Tape, filled T, empty T) (T, int) {
	switch t.Intn(3) {
	case 0:
		var zero T
		return zero, 0
	case 1:
		return empty, 1
	}
	return filled, 2
}

func genRecord(t *goracle.Tape, i int) evidence.Record {
	r := evidence.Record{Test: fmt.Sprintf("Test%d/%s", i, word(t)), File: word(t), Property: word(t), Unit: word(t), Path: word(t),
		Route: routes[t.Intn(len(routes))], Seed: seeds[t.Intn(len(seeds))], Histories: t.Intn(3), Checkpoint: word(t),
		Work: seeds[t.Intn(len(seeds))], Ratio: uint64(t.Intn(3)), Clocked: t.Bool(), Digest: word(t), Kind: word(t), Law: word(t),
		Detail: word(t), Comparison: word(t), Authority: word(t), History: word(t), Token: word(t)}
	r.Reach, _ = shape(t, map[string]int{word(t): t.Intn(3)}, map[string]int{})
	r.Hits, _ = shape(t, map[string]bool{word(t): t.Bool()}, map[string]bool{})
	r.Branches, _ = shape(t, map[string]uint8{word(t): uint8(t.Intn(256))}, map[string]uint8{})
	r.Operands, _ = shape(t, map[string][]string{word(t): {word(t)}}, map[string][]string{})
	r.Owns, _ = shape(t, []string{word(t), word(t)}, []string{})
	return r
}

func genTransport(t *goracle.Tape) transport {
	var h transport
	for i := range t.Intn(5) {
		h.Records = append(h.Records, genRecord(t, i))
	}
	for i := range t.Intn(3) {
		h.Strays = append(h.Strays, stray{Name: []string{"record-7.partial", "notes.txt", "r.json.partial", "README"}[t.Intn(4)], Test: fmt.Sprintf("Stray%d", i)})
	}
	for range t.Intn(4) {
		w := evidence.Witness{Version: t.Intn(2), File: word(t), Property: word(t), Unit: word(t), Path: word(t), Seed: seeds[t.Intn(len(seeds))],
			History: json.RawMessage(histories[t.Intn(len(histories))])}
		if t.Intn(5) > 0 {
			w.Test = "Test/" + word(t)
		}
		w.Enters, _ = shape(t, []string{word(t)}, []string{})
		h.Tokens = append(h.Tokens, token{Witness: w, Damage: []string{"", "", "truncate", "bang", "pad"}[t.Intn(5)]})
	}
	// Strays share names, and the last one written wins.
	slices.Reverse(h.Strays)
	h.Strays = slices.CompactFunc(h.Strays, func(a, b stray) bool { return a.Name == b.Name })
	return h
}

func sortRecords(rs []evidence.Record) []evidence.Record {
	slices.SortFunc(rs, func(a, b evidence.Record) int { return strings.Compare(a.Test, b.Test) })
	return rs
}

func expectTransport(h transport) goracle.Trace[outcome] {
	records := sortRecords(slices.Clone(h.Records))
	var tokens []*evidence.Witness
	for _, tk := range h.Tokens {
		if tk.Damage != "" || tk.Witness.Test == "" {
			tokens = append(tokens, nil)
			continue
		}
		tokens = append(tokens, &tk.Witness)
	}
	return goracle.Trace[outcome]{{Checkpoint: "read", Value: outcome{Records: records}}, {Checkpoint: "concurrent read", Value: outcome{Records: records}},
		{Checkpoint: "tokens", Value: outcome{Tokens: tokens}}}
}

func damage(tok, how string) string {
	switch how {
	case "truncate":
		return tok[:len(tok)-1]
	case "bang":
		return tok[:len(tok)/2] + "!" + tok[len(tok)/2:]
	case "pad":
		return tok + "="
	}
	return tok
}

// concurrently writes every record from its own goroutine while a reader
// reads until it sees them all, and returns every distinct record it saw.
func concurrently(dir string, records []evidence.Record) ([]evidence.Record, error) {
	var wg sync.WaitGroup
	errs := make([]error, len(records))
	for i, r := range records {
		wg.Go(func() { errs[i] = r.Write(dir) })
	}
	seen := map[string]evidence.Record{}
	var readErr error
	for range 10000 {
		got, err := evidence.Read(dir)
		if err != nil {
			readErr = err
			break
		}
		for _, r := range got {
			b, _ := json.Marshal(r)
			seen[string(b)] = r
		}
		if len(got) == len(records) {
			break
		}
	}
	wg.Wait()
	if err := errors.Join(append(errs, readErr)...); err != nil {
		return nil, err
	}
	var out []evidence.Record
	for _, r := range seen {
		out = append(out, r)
	}
	return sortRecords(out), nil
}

func driveTransport(h transport, rec *goracle.Recorder[outcome]) error {
	dirs := [2]string{}
	for i := range dirs {
		d, err := os.MkdirTemp("", "evidence-oracle-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(d)
		dirs[i] = d
	}
	for _, s := range h.Strays {
		b, err := json.Marshal(evidence.Record{Test: s.Test})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dirs[0], s.Name), b, 0o600); err != nil {
			return err
		}
	}
	for _, r := range h.Records {
		if err := r.Write(dirs[0]); err != nil {
			return err
		}
	}
	read, err := evidence.Read(dirs[0])
	if err != nil {
		rec.Observe("read", outcome{Error: err.Error()})
		return nil
	}
	var records []evidence.Record
	for _, r := range read {
		records = append(records, r)
	}
	rec.Observe("read", outcome{Records: sortRecords(records)})
	raced, err := concurrently(dirs[1], h.Records)
	if err != nil {
		rec.Observe("concurrent read", outcome{Error: err.Error()})
		return nil
	}
	rec.Observe("concurrent read", outcome{Records: raced})
	var tokens []*evidence.Witness
	for _, tk := range h.Tokens {
		w, err := evidence.Decode(damage(tk.Witness.Token(), tk.Damage))
		if err != nil {
			tokens = append(tokens, nil)
			continue
		}
		tokens = append(tokens, &w)
	}
	rec.Observe("tokens", outcome{Tokens: tokens})
	return nil
}

func checkTransport(_ transport, got, want goracle.Trace[outcome]) *goracle.Violation {
	law := func(cp string) string {
		if cp == "tokens" {
			return "replay token"
		}
		return "record transport"
	}
	for i := range max(len(got), len(want)) {
		if i >= len(got) || i >= len(want) || got[i].Checkpoint != want[i].Checkpoint {
			cp := "end"
			if i < len(want) {
				cp = want[i].Checkpoint
			}
			return &goracle.Violation{Law: law(cp), Checkpoint: cp, Difference: "the trace has another checkpoint here"}
		}
		if v := goracle.Differs(want[i].Checkpoint, law(want[i].Checkpoint), got[i].Value, want[i].Value); v != nil {
			return v
		}
	}
	return nil
}

// reachedTransport reads the states from the history.
func reachedTransport(h transport, _, _ goracle.Trace[outcome]) []string {
	var out []string
	add := func(ok bool, s string) {
		if ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, s := range h.Strays {
		add(strings.HasSuffix(s.Name, ".partial"), "partial file")
	}
	add(len(h.Records) >= 3, "racing writers")
	for _, r := range h.Records {
		add(r.Owns != nil && len(r.Owns) == 0 || r.Reach != nil && len(r.Reach) == 0, "empty but not nil")
		add(r.Seed > 1<<53, "seed beyond float precision")
	}
	for _, tk := range h.Tokens {
		add(tk.Damage != "", "damaged token")
		add(tk.Witness.Test == "", "witness without a test")
	}
	return out
}

// The contract block's example.
var transportContract = transport{
	Records: []evidence.Record{{Test: "TestQuota/fixed_seed", Route: evidence.FixedSeed, Seed: math.MaxUint64, Owns: []string{}, Kind: "violation"}},
	Strays:  []stray{{Name: "record-7.partial", Test: "TestPending"}},
	Tokens: []token{{Witness: evidence.Witness{Version: 1, Test: "TestQuota", History: json.RawMessage(`[1,2,3]`)}},
		{Witness: evidence.Witness{Version: 1, Test: "TestQuota", History: json.RawMessage(`[1,2,3]`)}, Damage: "pad"}},
}

var recordTransport = goracle.Property[transport, outcome]{
	ID: "evidence-transport",
	Law: goracle.Law{Name: "record transport",
		Statement: "For every directory of the grammar, Read returns exactly the records Write wrote, field for field and keyed by test, and nothing from files whose names do not end in .json, also while writers race the reader. Decode returns exactly the witness a token was made from and refuses a damaged token or a witness without a test.",
		Authority: "docs/bug-search.md, Evidence contract. docs/reference.md, Replay and fuzzing. Upstream oracle-gaps capture-records.",
		Limits:    "Valid UTF-8 and compact JSON histories without HTML characters. Duplicate tests, malformed .json files and witness versions above 1 are not drawn."},
	Owns:     []string{"evidence.go#Record.Write", "evidence.go#Read", "evidence.go#Witness.Token", "evidence.go#Decode"},
	Cases:    []goracle.Case[transport]{{Name: "contract example", History: transportContract}},
	Generate: genTransport,
	Runs:     100,
	Seeds:    []uint64{20261213},
	States:   []string{"partial file", "racing writers", "empty but not nil", "seed beyond float precision", "damaged token", "witness without a test"},
	Constructed: []goracle.Construction[transport]{
		{Name: "crowded directory", Enters: []string{"partial file", "racing writers", "empty but not nil", "seed beyond float precision"}, Build: func(h transport) transport {
			h.Strays = []stray{{Name: "r.json.partial", Test: "StrayPartial"}}
			for i := len(h.Records); i < 4; i++ {
				h.Records = append(h.Records, evidence.Record{Test: fmt.Sprintf("Test%d", i)})
			}
			h.Records[0].Owns, h.Records[0].Seed = []string{}, math.MaxUint64
			return h
		}},
		{Name: "bad tokens", Enters: []string{"damaged token", "witness without a test"}, Build: func(h transport) transport {
			w := evidence.Witness{History: json.RawMessage(`0`)}
			h.Tokens = append(h.Tokens, token{Witness: w}, token{Witness: evidence.Witness{Test: "T", History: w.History}, Damage: "truncate"})
			return h
		}},
	},
	Reached: reachedTransport,
	Model:   expectTransport,
	Driver:  driveTransport,
	Check:   checkTransport,
	Calibrations: []goracle.Calibration[transport, outcome]{
		{Name: "partial file read", Case: "contract example", Law: "record transport", Corrupt: func(t goracle.Trace[outcome]) goracle.Trace[outcome] {
			t[0].Value.Records = append(t[0].Value.Records, evidence.Record{Test: "TestPending"})
			return t
		}},
		{Name: "empty list read as null", Case: "contract example", Law: "record transport", Corrupt: func(t goracle.Trace[outcome]) goracle.Trace[outcome] {
			t[0].Value.Records[0].Owns = nil
			return t
		}},
		{Name: "seed read through a float", Case: "contract example", Law: "record transport", Corrupt: func(t goracle.Trace[outcome]) goracle.Trace[outcome] {
			t[1].Value.Records[0].Seed = uint64(float64(t[1].Value.Records[0].Seed) / 2)
			return t
		}},
		{Name: "padded token accepted", Case: "contract example", Law: "replay token", Corrupt: func(t goracle.Trace[outcome]) goracle.Trace[outcome] {
			t[2].Value.Tokens[1] = t[2].Value.Tokens[0]
			return t
		}},
	},
}

func TestRecordTransportOracle(t *testing.T) { recordTransport.Run(t) }
