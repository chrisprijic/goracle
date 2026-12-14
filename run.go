package goracle

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
)

func appendJSON(path string, value any) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(value), f.Close())
}

func testFile() string {
	var pcs [32]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs[:])])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.File, "_test.go") {
			return filepath.Base(frame.File)
		}
		if !more {
			return ""
		}
	}
}

type declarationKey struct{ file, id string }

var registrations sync.Map

func registerProperty(t *testing.T, file, id string) {
	t.Helper()
	key := declarationKey{file, id}
	previous, loaded := registrations.LoadOrStore(key, t.Name())
	if loaded && previous != t.Name() {
		t.Fatalf("duplicate oracle property %q in %s, already registered in %s", id, file, previous)
	}
	entry := struct {
		test *testing.T
		key  declarationKey
	}{t, key}
	if _, active := registrations.LoadOrStore(entry, true); active {
		t.Fatalf("duplicate oracle property %q in %s", id, file)
	}
	t.Cleanup(func() { registrations.Delete(entry) })
}

// Run registers one subtest per case, campaign stream, self-check and discovery seed.
// Set GORACLE_MANIFEST to collect declarations without invoking drivers.
func (prop Property[H, V]) Run(t *testing.T) {
	t.Helper()
	p := prop.newRun()
	cfg, err := configFor(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.prepareHistories(); err != nil {
		t.Fatal(err)
	}
	if p.Label != nil || p.Generate == nil {
		p.Cases = slices.Clone(p.Cases)
		for i, h := range p.Cases {
			if p.Label != nil {
				p.Cases[i].Name = p.Label(h.History)
			} else if h.Name == "" {
				p.Cases[i].Name = display(h.History)
			}
		}
	}
	if err := p.validate(); err != nil {
		t.Fatal(err)
	}
	if p.Timeout == 0 {
		p.Timeout = 120 * time.Second
	}
	file := testFile()
	if target := os.Getenv("GORACLE_TARGET_FILE"); target != "" && target != file {
		return
	}
	registerProperty(t, file, p.ID)
	if out := os.Getenv("GORACLE_MANIFEST"); out != "" {
		var histories any = len(p.Cases)
		if p.Generate != nil {
			histories = map[string]int{"runs": p.Runs}
		}
		err = appendJSON(out, map[string]any{"id": p.ID, "file": file, "test": t.Name(), "authority": p.Law.Authority, "histories": histories, "owns": p.Owns})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if cfg.Skips(p.ID) {
		return
	}
	var witness *evidence.Witness
	if token := os.Getenv(evidence.Replay); token != "" {
		w, err := evidence.Decode(token)
		if err != nil {
			t.Fatal(err)
		}
		if w.File != "" && w.File != file || w.Property != "" && w.Property != p.ID {
			return
		}
		witness = &w
		cfg.Path, cfg.Unit, cfg.Calibration = "", "", ""
	}
	dir := os.Getenv(evidence.Dir)
	discover := p.Histories.Runs > 0 && witness == nil && cfg.Path == "" && cfg.Calibration == "" && dir == ""
	var units []unit[H, V]
	if p.Generate != nil || len(p.Cases) > 0 {
		if units, err = p.units(cfg); err != nil {
			t.Fatal(err)
		}
	} else if !discover {
		t.Fatalf("%s has no fixed histories for replay or evidence, add Histories.Fixed", p.ID)
	}
	selected := selectedTests(t, dir)
	t.Run(p.ID, func(t *testing.T) {
		total := 0
		reach := map[string]int{}
		for _, u := range units {
			if witness != nil && witness.Unit != "" && witness.Unit != u.name {
				continue
			}
			t.Run(u.name, func(t *testing.T) {
				if !selected(t.Name()) || witness != nil && witness.Test != t.Name() {
					return
				}
				c := p.campaign()
				r := evidence.Record{Test: t.Name(), Property: p.ID, Unit: u.name, Route: u.route, Seed: u.seed, File: file, Owns: p.Owns, Ratio: uint64(math.Round(p.WorkRatio * 100))}
				r.Authority, r.Statement, r.Limits = p.Law.Authority, p.Law.Statement, p.Law.Limits
				r.Comparison = "contract"
				if p.Relation != nil {
					r.Comparison = "history-relation"
				}
				r.Kind = "interrupted"
				defer beginCapture(t, dir, &r)()
				var e example[H]
				if witness != nil {
					r.Route, r.Seed = FixedHistoryRoute, witness.Seed
					if err := data.Decode(witness.History, &e.history); err != nil {
						t.Fatal(err)
					}
					if b, err := data.Encode(&e.history); err != nil || !bytes.Equal(b, witness.History) {
						t.Fatal("saved history no longer matches this property's input type")
					}
					e.name, e.enters = "replay", witness.Enters
					e = c.inspect(e, false)
				} else {
					if strings.HasPrefix(u.name, "random seed: ") {
						t.Logf("GORACLE_SEED=%d", u.seed)
					}
					e = u.run(c)
				}
				if p.Timeout > 0 && time.Since(c.start) > p.Timeout {
					e.failure = failure(TimeoutError, "test exceeded %s", p.Timeout)
				}
				r.Kind = ""
				r.Digest = hex.EncodeToString(c.digest.Sum(nil))
				r.Path = cfg.Path
				r.Reach, r.Histories = c.reach, c.count
				if u.route != CalibrationRoute {
					total += c.count
					for state, n := range c.reach {
						reach[state] += n
					}
				}
				if e.failure != nil {
					r.Path = e.path
					r.Kind, r.Law, r.Checkpoint = string(e.failure.Kind), e.failure.Law, e.failure.Checkpoint
					r.Detail = e.describe(&r, p.Law)
					t.Error(r.Detail)
				}
				recordWitness(cfg, r)
				t.Logf("%d histories, reach %v", c.count, c.reach)
			})
		}
		if len(units) > 0 {
			t.Logf("%d histories, reach %v", total, reach)
		}
		if discover {
			p.discover(t, cfg)
		}
	})
}

func (e example[H]) describe(r *evidence.Record, law Law) string {
	msg := fmt.Sprintf("%s: %v", e.name, e.failure)
	if law.Statement != "" {
		msg += "\n" + law.Statement
	}
	if e.report != nil {
		msg += "\n" + e.report.Error()
	}
	if r.Route == CalibrationRoute || e.failure.Kind == GeneratorError || e.failure.Kind == DataError || e.failure.Kind == TimeoutError {
		return msg
	}
	if b, err := data.Encode(&e.history); err == nil {
		w := evidence.Witness{Version: 1, Test: r.Test, File: r.File, Unit: r.Unit, Property: r.Property, Seed: r.Seed, Path: e.path, History: b, Enters: e.enters}
		r.Token, r.History = w.Token(), string(b)
		module := reflect.TypeFor[Law]().PkgPath()
		msg += fmt.Sprintf("\ncounterexample: %s\nreplay: go run %s/cmd/goracle replay -case %s", b, module, r.Token)
	}
	return msg
}

// Fuzz feeds the same generator with Go's native byte corpus. Go owns
// minimization and persists failures under testdata/fuzz.
func (prop Property[H, V]) Fuzz(f *testing.F) {
	f.Helper()
	if os.Getenv("GORACLE_MANIFEST") != "" || os.Getenv(evidence.Replay) != "" {
		f.Skip("collecting or replaying one property")
	}
	p := prop.newRun()
	cfg, err := configFor(p.ID)
	if err != nil {
		f.Fatal(err)
	}
	if cfg.Path != "" {
		f.Skip("path replay")
	}
	if err := p.prepareHistories(); err != nil {
		f.Fatal(err)
	}
	if err := p.validate(); err != nil {
		f.Fatal(err)
	}
	if p.Generate == nil {
		f.Fatal("Fuzz requires Generate")
	}
	for _, s := range append([]uint64{0}, p.Seeds...) {
		tape := &Tape{source: stream(s, "")}
		if e := p.draw(tape, Construction[H]{}); e.failure != nil {
			f.Fatal(e.failure)
		}
		f.Add(tape.data)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		e := p.draw(&Tape{data: b}, Construction[H]{})
		if e.failure != nil {
			t.Fatal(e.failure)
		}
		if err := p.runOne(e.history, nil, nil).failure; err != nil {
			t.Fatalf("%s: %v\nhistory: %#v", p.ID, err, e.history)
		}
	})
}

// RegisterReplayType lets a saved interface value decode in a new process.
// Register the concrete type in test setup before the property runs.
func RegisterReplayType[T any]() { data.Register[T]() }
