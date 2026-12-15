package goracle

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/site"
)

// runUnit runs u as the subtest t under the unit's deadline. With
// GORACLE_EVIDENCE_DIR set, the unit also keeps the record the goracle
// command classifies, derived from the facts the unit gathered as it ran.
func (col *collection) runUnit(t *testing.T, r *registration, u unit) error {
	s := &unitState{t: t, property: r.id, name: u.raw, timeout: r.timeout}
	body := func(s *unitState) error {
		err := u.run(t, s)
		col.witness(t, s, err)
		return err
	}
	dir := col.config.evidence
	if dir == "" {
		return s.run(body)
	}
	rec := r.record
	rec.Test, rec.Unit, rec.Route = t.Name(), u.raw, u.route
	// The command reads the active record when the process dies before the
	// unit writes its own.
	active := filepath.Join(dir, "active")
	write := func(rec evidence.Record) error {
		b, _ := json.Marshal(rec)
		return os.WriteFile(active, b, 0o600)
	}
	rec.Kind = "interrupted"
	if err := write(rec); err != nil {
		return err
	}
	limit := col.config.workLimit
	bounded := func(rec *evidence.Record) {
		rec.Kind, rec.Law, rec.Checkpoint, rec.Detail = "violation", "bounded work", "work", site.BudgetExceeded{Limit: limit}.Error()
		rec.Difference = rec.Detail
	}
	site.Begin(limit)
	site.BeforeCut(func(stats site.Stats) {
		rec := rec
		bounded(&rec)
		rec.Work, rec.Clocked = stats.Work, stats.Clocked
		// The cut may end the process, so a failed write has no one to
		// tell. The active record then still names the unit.
		_ = write(rec)
	})
	s.digest = newDigest()
	err := s.run(body)
	stats := site.End()
	// A goroutine the unit left behind may still be cut and read rec, so
	// the final record is a copy.
	out := rec
	out.Path, out.Histories, out.Replay, out.Digest = s.path, s.histories, s.replay, hex.EncodeToString(s.digest.sum.Sum(nil))
	if s.seed != nil {
		out.Seed = *s.seed
	}
	out.Work, out.Clocked = stats.Work, stats.Clocked
	out.Hits, out.Infected, out.Branches, out.Operands = stats.Hits, stats.Infected, stats.Branches, stats.Operands
	out.Kind = ""
	if err != nil {
		out.Kind, out.Detail = "crash", err.Error()
	}
	switch v := s.verdict; {
	case limit > 0 && stats.Work > limit:
		bounded(&out)
	case s.timedOut:
		out.Kind = "timeout"
	case v != nil:
		out.Kind, out.Law, out.Checkpoint, out.History, out.Difference = "violation", v.Violation.Law, v.Violation.Checkpoint, v.History, v.Violation.Difference
		if x := v.Violation.Values; x != nil {
			out.Difference += "\nActual: " + data.Display(x.Actual) + "\nExpected: " + data.Display(x.Expected)
		}
	}
	return errors.Join(err, out.Write(dir), os.Remove(active))
}

// witness appends the line a guarded replay counts, as upstream's
// oracleReplayReporter does (oracle-replay-witness.ts lines 20 to 59 and
// 111 to 154), once s has judged the history a path or token replays
// before its deadline. A unit that judged nothing, such as one whose path
// selects no history, writes none. A failed write never fails the unit,
// and goes to standard error where upstream drops it.
func (col *collection) witness(t *testing.T, s *unitState, err error) {
	config := col.config
	if config.witness == "" || config.saved == nil && config.replay.Path == "" || s.histories == 0 || s.expired() {
		return
	}
	var path *string
	if s.path != "" {
		path = &s.path
	}
	line := struct {
		Property string  `json:"property"`
		Seed     *uint64 `json:"seed"`
		Path     *string `json:"path"`
		NumRuns  int     `json:"numRuns"`
		Failed   bool    `json:"failed"`
		File     string  `json:"file"`
		Test     string  `json:"test"`
		Unit     string  `json:"unit"`
	}{s.property, s.seed, path, s.histories, err != nil, col.file, t.Name(), s.name}
	if err := appendJSON(config.witness, line); err != nil {
		fmt.Fprintf(os.Stderr, "goracle: %s: %s: %s: %v\n", s.property, s.name, config.prefix.Name(protocol.ReplayWitness), err)
	}
}
