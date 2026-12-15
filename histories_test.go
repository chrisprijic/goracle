package goracle_test

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
	"go.ymotongpoo.com/pbt"
)

func TestPBTFailure(t *testing.T) {
	change := os.Getenv("GORACLE_SHRINK_FAULT")
	if change == "" {
		for _, fault := range []string{"law", "checkpoint", "driver"} {
			cmd := exec.Command(os.Args[0], "-test.run=^TestPBTFailure$", "-test.v")
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "GORACLE_SHRINK_FAULT="+fault, "GORACLE_SEED=42")
			out, err := cmd.CombinedOutput()
			log := string(out)
			if err == nil || !strings.Contains(log, "tried [10 1]") ||
				!strings.Contains(log, `Fixed case "budget at spend", history []int{10, 2}`) ||
				fault == "driver" && !strings.Contains(log, "offline") {
				t.Errorf("%s: %v\n%s", fault, err, out)
			}
		}
		return
	}

	p := goracle.Property[[]int, bool]{
		ID: "spend", Owns: []string{"quota.go"}, Law: goracle.Law{Name: "budget"},
		Histories: goracle.DiscoveryHistories[[]int]{
			Runs: 20,
			Arbitrary: pbt.Custom("requests", func(pt *pbt.T) []int {
				n := pbt.SampledFrom([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}).Draw(pt, "extra")
				h := []int{10, n}
				pt.Cleanup(func() { clear(h) })
				return h
			}),
		},
		Model: func([]int) goracle.Trace[bool] {
			return goracle.Trace[bool]{{Checkpoint: "spend", Value: false}}
		},
		Driver: func(h []int, r *goracle.Recorder[bool]) error {
			if h[1] == 1 {
				t.Log("tried", h)
				if change == "driver" {
					return errors.New("offline")
				}
			}
			r.Observe("spend", true)
			return nil
		},
		Check: func(h []int, got, want goracle.Trace[bool]) *goracle.Violation {
			v := goracle.Exact(got, want)
			if v != nil && h[1] == 1 {
				if change == "law" {
					v.Law = "unit"
				} else {
					v.Checkpoint = "unit"
				}
			}
			return v
		},
	}
	p.Run(t)
}

func TestPBTDiscovery(t *testing.T) {
	p := identity()
	p.Owns = []string{"identity.go"}
	p.Histories = goracle.DiscoveryHistories[int]{
		Fixed:     []goracle.FixedHistory[int]{{Name: "zero"}},
		Arbitrary: pbt.Just(1), Runs: 3, FixedSeeds: []uint64{42},
	}
	var checks []int
	p.Check = func(n int, got, want goracle.Trace[int]) *goracle.Violation {
		checks = append(checks, n)
		return goracle.Exact(got, want)
	}
	cfg, err := goracle.ReadRunConfig()
	if err != nil {
		t.Fatal(err)
	}
	p.Run(t)
	want := append([]int{0}, slices.Repeat([]int{1}, 6*cfg.Multiplier)...)
	if !slices.Equal(checks, want) {
		t.Fatalf("fixed case and two campaigns: got %v, want %v", checks, want)
	}

	dir := t.TempDir()
	t.Setenv(string(protocol.EvidenceDir), dir)
	checks = nil
	p.ID = "fixed-evidence"
	p.Run(t)
	records, err := evidence.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(checks, []int{0}) || len(records) != 2 {
		t.Fatalf("wanted only the case and determinism control, got checks %v, records %v", checks, records)
	}
}
