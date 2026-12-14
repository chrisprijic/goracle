package goracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/site"
)

func selectedTests(t *testing.T, dir string) func(string) bool {
	t.Helper()
	if dir != "" {
		buf, err := os.ReadFile(filepath.Join(dir, "selected"))
		if err == nil {
			var selected []string
			if err := json.Unmarshal(buf, &selected); err != nil {
				t.Fatal(err)
			}
			return func(test string) bool { return slices.Contains(selected, test) }
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	return func(string) bool { return true }
}

func beginCapture(t *testing.T, dir string, r *evidence.Record) func() {
	t.Helper()
	if dir == "" {
		return func() {}
	}
	if v, ok := os.LookupEnv("GORACLE_WORK_LIMIT"); ok {
		limit, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		// The runner reads the active record when the process dies before the
		// unit writes its own.
		path := filepath.Join(dir, "active")
		save := func(active evidence.Record) error {
			b, err := json.Marshal(active)
			if err != nil {
				return err
			}
			return os.WriteFile(path, b, 0600)
		}
		begun := *r
		if err := save(begun); err != nil {
			t.Fatal(err)
		}
		site.Begin(limit)
		site.BeforeCut(func(stats site.Stats) {
			f := budgetFailure(site.BudgetExceeded{Limit: limit})
			cut := begun
			cut.Kind, cut.Law, cut.Checkpoint, cut.Detail = string(f.Kind), f.Law, f.Checkpoint, f.Difference
			cut.Work, cut.Clocked = stats.Work, stats.Clocked
			if err := save(cut); err != nil {
				panic(err)
			}
		})
		return func() {
			stats := site.End()
			r.Work, r.Clocked = stats.Work, stats.Clocked
			r.Hits, r.Infected, r.Operands, r.Branches = stats.Hits, stats.Infected, stats.Operands, stats.Branches
			if err := r.Write(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	return func() {
		if err := r.Write(dir); err != nil {
			t.Fatal(err)
		}
	}
}

func budgetFailure(err error) *Failure {
	if _, ok := err.(site.BudgetExceeded); ok {
		return &Failure{Kind: LawViolation, Violation: Violation{Law: "bounded work", Checkpoint: "work", Difference: fmt.Sprint(err)}}
	}
	return nil
}
