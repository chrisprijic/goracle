package goracle

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/meter"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/route"
)

// runUnit runs u as the subtest t under the unit's deadline. With
// GORACLE_EVIDENCE_DIR set, the unit also keeps the record the goracle
// command classifies, derived from the facts the unit gathered as it ran.
func (col *collection) runUnit(t *testing.T, r *registration, u unit) error {
	s := &unitState{t: t, property: r.id, name: u.raw, timeout: r.timeout, route: u.route}
	body := func(s *unitState) error { return u.run(t, s) }
	dir := col.config.evidence
	if dir == "" {
		return s.run(body)
	}
	rec := r.record
	rec.Test, rec.Unit, rec.Route = t.Name(), u.raw, u.route
	limit := col.config.workLimit
	bounded := func(rec *evidence.Record) {
		rec.Kind, rec.Law, rec.Checkpoint, rec.Detail = "violation", "bounded work", "work", meter.BudgetExceeded{Limit: limit}.Error()
		rec.Difference = rec.Detail
	}
	// The active record names the unit when its process ends inside it.
	// Each change to it is written whole under mu, so a cut on another
	// goroutine and the unit's own first write land in either order. mu
	// also guards the unit's context, which the cut reads.
	var mu sync.Mutex
	var ctx context.Context
	active := rec
	active.Phase = evidence.Active
	publish := func(change func(*evidence.Record)) error {
		mu.Lock()
		defer mu.Unlock()
		change(&active)
		return active.Write(dir)
	}
	// The window lock is held until the unit's last record is written, so
	// a unit that another goroutine starts never replaces them.
	seq := meter.Begin(limit, func(stats meter.Stats) {
		// The cut may end the process, so a failed write has no one to
		// tell. The active record then still names the unit. A cut once
		// the unit's context has passed its deadline records its timeout,
		// since the unit discards what it does after its deadline. The
		// context runs on the wall clock, while time.Now inside UseClock
		// reads virtual time.
		_ = publish(func(a *evidence.Record) {
			a.Seq, a.Work, a.Clocked = stats.Seq, stats.Work, stats.Clocked
			if ctx != nil && ctx.Err() == context.DeadlineExceeded {
				a.Kind = "timeout"
				return
			}
			bounded(a)
		})
	})
	defer meter.Release()
	if err := publish(func(a *evidence.Record) { a.Seq = seq }); err != nil {
		return err
	}
	// A unit keeps no verdict it accepts after a cut, as upstream keeps no
	// early row after a spin row (oracle-gaps/check.mjs lines 170 to 190).
	// Nor does a cut's route change after it.
	var written error
	s.early = func(v *Violation, on route.Route) {
		mu.Lock()
		defer mu.Unlock()
		if active.Kind == "" {
			written = errors.Join(written, evidence.Record{Key: rec.Key, Phase: evidence.Verdict, Seq: seq, Property: rec.Property, Route: on, Kind: "violation", Law: v.Law, Checkpoint: v.Checkpoint}.Write(dir))
		}
	}
	s.reroute = func(r route.Route) {
		mu.Lock()
		defer mu.Unlock()
		if active.Kind == "" && active.Route != r {
			active.Route = r
			written = errors.Join(written, active.Write(dir))
		}
	}
	s.digest = newDigest()
	err := s.run(func(s *unitState) error {
		mu.Lock()
		ctx = s.ctx
		mu.Unlock()
		return body(s)
	})
	// End waits for a cut to be saved, so active holds what the cut
	// decided.
	stats := meter.End()
	out := rec
	out.Phase, out.Seq, out.Route = evidence.Final, seq, s.route
	out.Path, out.Histories, out.Replay, out.Digest = s.path, s.histories, s.replay, hex.EncodeToString(s.digest.sum.Sum(nil))
	if s.seed != nil {
		out.Seed = *s.seed
	}
	out.Work, out.Clocked, out.Leaked = stats.Work, stats.Clocked, stats.Leaked
	out.Hits, out.Infected, out.Branches, out.Operands = stats.Hits, stats.Infected, stats.Branches, stats.Operands
	if err != nil {
		out.Kind, out.Detail = "crash", err.Error()
	}
	switch v := s.verdict; {
	case active.Kind == "violation":
		out.Route = active.Route
		bounded(&out)
	case active.Kind == "timeout", s.timedOut:
		out.Kind = "timeout"
	case v != nil:
		out.Kind, out.Law, out.Checkpoint, out.History, out.Difference = "violation", v.Violation.Law, v.Violation.Checkpoint, v.History, v.Violation.Difference
		if x := v.Violation.Values; x != nil {
			out.Difference += "\nActual: " + data.Display(x.Actual) + "\nExpected: " + data.Display(x.Expected)
		}
	case s.deadlock:
		out.Kind, out.Law, out.Difference = "violation", "no progress", out.Detail
	}
	startup := meter.Startup()
	return errors.Join(err, written, out.Write(dir), evidence.Record{Phase: evidence.Startup, Hits: startup.Hits, Infected: startup.Infected, Branches: startup.Branches}.Write(dir))
}

// witness appends the line a guarded replay counts, as upstream's
// oracleReplayReporter does (oracle-replay-witness.ts lines 20 to 59 and
// 111 to 154), for a unit that a replay selects and that ran numRuns
// histories at s.seed and s.path before its deadline. A unit that ran
// none, such as one whose path selects no history, writes none. A failed
// write never fails the unit, and goes to standard error where upstream
// drops it.
func (col *collection) witness(t *testing.T, s *unitState, numRuns int, failed bool) {
	config := col.config
	if config.witness == "" || numRuns == 0 || s.expired() {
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
	}{s.property, s.seed, path, numRuns, failed, col.file, t.Name(), s.name}
	if err := appendJSON(config.witness, line); err != nil {
		fmt.Fprintf(os.Stderr, "goracle: %s: %s: %s: %v\n", s.property, s.name, config.prefix.Name(protocol.ReplayWitness), err)
	}
}

// witnessed runs a unit that a replay selects, then appends its witness.
func (col *collection) witnessed(run func(*testing.T, *unitState) error) func(*testing.T, *unitState) error {
	return func(t *testing.T, u *unitState) error {
		err := run(t, u)
		col.witness(t, u, u.histories, err != nil)
		return err
	}
}
