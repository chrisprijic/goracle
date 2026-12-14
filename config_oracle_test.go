// Configuration is process-wide. Each history starts before the first read.
//
//	Configure(Config{EnvPrefix: "SHOP"}) // → reads SHOP_SEED
//	ReadRunConfig() // → a copy of the same selection after an environment change
package goracle_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

type selectionHistory struct {
	FirstRead bool
	Path      bool
	Change    string
}

type selection struct {
	Refused, Registered, Other, Replay, SkipOther, SkipFault bool
	Seed                                                     uint64
	Route                                                    g.Route
}

func TestProcessConfig(t *testing.T) {
	p := g.Property[selectionHistory, selection]{
		ID:   "process-config",
		Owns: []string{"config.go#Configure", "config.go#ReadRunConfig", "route.go#AssertRegistered", "route.go#RunConfig.SkipsCalibration", "manual.go#RunCampaign"},
		Law: g.Law{
			Name:      "snapshot",
			Statement: "Reads share one replay selection and registry. A conflicting configuration cannot change them. The last campaign registration determines the reported route.",
			Authority: "docs/reference.md Replay and fuzzing, Custom runners and Configure",
			Limits:    "One id, two prefixes, valid replay paths. A new subprocess isolates each history.",
		},
		Cases: []g.Case[selectionHistory]{
			{Name: "first registry lookup", History: selectionHistory{FirstRead: true}},
			{Name: "environment", History: selectionHistory{Change: "environment"}},
			{Name: "same", History: selectionHistory{Path: true}},
			{Name: "seed", History: selectionHistory{Change: "seed"}},
			{Name: "path", History: selectionHistory{Path: true, Change: "path"}},
			{Name: "calibration", History: selectionHistory{Path: true, Change: "calibration"}},
		},
		Model: func(h selectionHistory) g.Trace[selection] {
			s := selection{Registered: true, Seed: 7, Route: g.FixedSeedRoute}
			if h.FirstRead {
				s.Refused = true
				s.Other = true
				s.Seed = 3
			}
			if h.Change == "seed" || h.Change == "path" || h.Change == "calibration" {
				s.Refused = true
			}
			if h.Path {
				s.Replay = true
				s.SkipOther = true
				s.SkipFault = true
				s.Route = g.FixedHistoryRoute
			}
			return g.Trace[selection]{{Checkpoint: "read", Value: s}}
		},
		Driver: func(h selectionHistory, r *g.Recorder[selection]) error {
			dir, err := os.MkdirTemp("", "goracle-config-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			input, err := json.Marshal(h)
			if err != nil {
				return err
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestSelectionChild$")
			cmd.Env = []string{"GORACLE_CONFIG_CHILD=" + string(input), "GORACE=atexit_sleep_ms=0", "ORACLE_SEED=3", "SHOP_SEED=7", evidence.Dir + "=" + dir}
			if h.Path {
				cmd.Env = append(cmd.Env, "SHOP_PATH=0", "SHOP_PROPERTY=item", "SHOP_CALIBRATION=swap")
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			line, _, _ := strings.Cut(string(out), "\n")
			var got selection
			if err = json.Unmarshal([]byte(line), &got); err != nil {
				return fmt.Errorf("%w: %s", err, out)
			}
			rows, err := evidence.Read(dir)
			if err != nil {
				return err
			}
			got.Route = rows["TestSelectionChild"].Route
			r.Observe("read", got)
			return nil
		},
		Calibrations: []g.Calibration[selectionHistory, selection]{
			{Name: "reread seed", Case: "environment", Law: "snapshot", Corrupt: func(t g.Trace[selection]) g.Trace[selection] { t[0].Value.Seed = 9; return t }},
			{Name: "lost route", Case: "same", Law: "snapshot", Corrupt: func(t g.Trace[selection]) g.Trace[selection] { t[0].Value.Route = g.RandomSeedRoute; return t }},
		},
	}
	p.Run(t)
}

func TestSelectionChild(t *testing.T) {
	raw := os.Getenv("GORACLE_CONFIG_CHILD")
	if raw == "" {
		return
	}
	var h selectionHistory
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatal(err)
	}
	cfg := g.Config{EnvPrefix: "SHOP", Registry: []string{"item"}}
	var s selection
	if h.FirstRead {
		if err := g.AssertRegistered("item"); err != nil {
			t.Fatal(err)
		}
		s.Refused = g.Configure(cfg) != nil
	} else {
		if err := g.Configure(cfg); err != nil {
			t.Fatal(err)
		}
		first, err := g.ReadRunConfig()
		if err != nil {
			t.Fatal(err)
		}
		*first.Seed = 99
		first.Path = "99"
		switch h.Change {
		case "environment", "seed":
			t.Setenv("SHOP_SEED", "9")
		case "path":
			t.Setenv("SHOP_PATH", "1")
		case "calibration":
			t.Setenv("SHOP_CALIBRATION", "other")
		}
		if h.Change != "environment" {
			s.Refused = g.Configure(cfg) != nil
		}
		cfg.Registry[0] = "other"
	}
	s.Registered = g.AssertRegistered("item") == nil
	s.Other = g.AssertRegistered("other") == nil
	g.RunCampaign(t, "item", "", []string{"config.go#Configure"}, func(c *g.Campaign, cfg g.RunConfig) error {
		c.Register(g.RandomSeedRoute, 0)
		params, err := cfg.Parameters("item", 3)
		if err != nil {
			return err
		}
		c.Register(params.Route(), params.Seed)
		s.Seed = params.Seed
		s.Replay = cfg.ReplayRequested()
		s.SkipOther = cfg.Skips("other")
		s.SkipFault = cfg.SkipsCalibration("item", "other") && !cfg.SkipsCalibration("item", "swap")
		if err = json.NewEncoder(os.Stdout).Encode(s); err != nil {
			return err
		}
		return c.Record(s)
	})
}
