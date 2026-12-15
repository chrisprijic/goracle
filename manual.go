package goracle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"os"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// Campaign lets a custom runner register its route and completed histories.
// A test that never registers a route cannot earn a reproducible kill.
type Campaign struct {
	record evidence.Record
	digest hash.Hash
	// registered saves the record again, because the unit began without a route.
	registered func()
}

// Register names the parameters actually used by this campaign. The last
// registration wins. Register before starting the driver.
func (c *Campaign) Register(route Route, seed uint64) {
	c.record.Route, c.record.Seed = route, seed
	if c.registered != nil {
		c.registered()
	}
}

// Record appends the public observations of one completed history.
func (c *Campaign) Record(trace any) error {
	b, err := data.Encode(trace)
	if err != nil {
		return failure(DataError, "campaign trace: %w", err)
	}
	c.digest.Write(b)
	c.digest.Write([]byte{'\n'})
	c.record.Histories++
	return nil
}

// RunCampaign adapts a hand-written campaign to replay and mutation evidence.
// Return a *Failure of kind LawViolation to report a behavioral failure.
func RunCampaign(t *testing.T, id, unit string, owns []string, run func(*Campaign, RunConfig) error) {
	t.Helper()
	cfg, err := configFor(id)
	if err != nil {
		t.Fatal(err)
	}
	if id == "" || len(owns) == 0 || run == nil {
		t.Fatal("RunCampaign needs a property, owner and run function")
	}
	file := testFile()
	if target := os.Getenv(string(protocol.TargetFile)); target != "" && target != file {
		return
	}
	if cfg.Skips(id) || cfg.Path != "" && cfg.Unit != unit || os.Getenv(string(protocol.Replay)) != "" {
		return
	}
	if path := os.Getenv(string(protocol.Manifest)); path != "" {
		if err := appendJSON(path, map[string]any{"id": id, "test": t.Name(), "unit": unit, "owns": owns, "file": file}); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := os.Getenv(string(protocol.EvidenceDir))
	if !selectedTests(t, dir)(t.Name()) {
		return
	}
	c := Campaign{record: evidence.Record{Test: t.Name(), File: file, Property: id, Unit: unit, Owns: owns, Path: cfg.Path, Kind: "interrupted"}, digest: sha256.New()}
	end, save := capture(t, dir, &c.record)
	defer end()
	c.registered = save
	err = invoke(&c, cfg, run)
	r := &c.record
	r.Comparison = "custom"
	r.Digest = hex.EncodeToString(c.digest.Sum(nil))
	r.Kind = ""
	if err == nil && r.Histories == 0 {
		err = fmt.Errorf("no completed history")
	}
	if err != nil {
		r.Kind, r.Detail = string(DriverError), err.Error()
		var f *Failure
		if errors.As(err, &f) {
			r.Kind, r.Law, r.Checkpoint = string(f.Kind), f.Law, f.Checkpoint
		}
		t.Error(err)
	}
	recordWitness(cfg, *r)
}

func invoke(c *Campaign, cfg RunConfig, run func(*Campaign, RunConfig) error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			if cut, ok := v.(error); ok && budgetFailure(cut) != nil {
				err = budgetFailure(cut)
			} else {
				err = fmt.Errorf("panic: %v", v)
			}
		}
	}()
	return run(c, cfg)
}

func recordWitness(cfg RunConfig, r evidence.Record) {
	if cfg.Witness != "" && cfg.Path != "" && cfg.Seed != nil && *cfg.Seed == r.Seed && cfg.Property == r.Property && cfg.Path == r.Path {
		_ = appendJSON(cfg.Witness, map[string]any{"property": r.Property, "file": r.File, "seed": r.Seed, "path": r.Path, "unit": r.Unit, "numRuns": r.Histories, "failed": r.Kind != ""})
	}
}
