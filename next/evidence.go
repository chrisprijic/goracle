package goracle

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/site"
)

// runUnit runs u as the subtest t under the unit's deadline. With
// GORACLE_EVIDENCE_DIR set, the unit also keeps the record the goracle
// command classifies, derived from the facts the unit gathered as it ran.
func (col *collection) runUnit(t *testing.T, r *registration, u unit) error {
	s := &unitState{property: r.id, name: u.raw, timeout: r.timeout, route: u.route}
	body := func(s *unitState) error { return u.run(t, s) }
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
	out.Path, out.Histories, out.Digest = s.path, s.histories, hex.EncodeToString(s.digest.sum.Sum(nil))
	if s.seed != nil {
		out.Seed = *s.seed
	}
	out.Work, out.Clocked = stats.Work, stats.Clocked
	out.Hits, out.Infected, out.Branches, out.Operands = stats.Hits, stats.Infected, stats.Branches, stats.Operands
	out.Kind = ""
	if err != nil {
		out.Kind, out.Detail = "crash", err.Error()
	}
	var v *ViolationError
	switch {
	case limit > 0 && stats.Work > limit:
		bounded(&out)
	case s.timedOut:
		out.Kind = "timeout"
	case errors.As(err, &v):
		out.Kind, out.Law, out.Checkpoint, out.History = "violation", v.Violation.Law, v.Violation.Checkpoint, v.History
	}
	return errors.Join(err, out.Write(dir), os.Remove(active))
}
