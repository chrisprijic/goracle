// This oracle owns the pnpm marker rule and the snapshot lock: when a pnpm
// install's marker counts as the command's, and how two snapshot runs of one
// repo share it. It owns setup.go#markerWritten, snapshot.go#Snapshot and
// snapshot.go#lockRepo.
//
//	markerWritten(nil, &t, start)           // → true when t falls in start's second or later
//	go Snapshot(repo, o); Snapshot(repo, o) // → one created, one waits and finds it up to date
//
// The laws. For every pnpm marker and command start, the marker counts as
// the command's exactly when the command left it new or with another time
// than before, and that time falls in the start's own second or later
// (marker). For every two snapshot runs of one repo, concurrent or not, the
// snapshot each leaves is one complete, sealed build, each sees up-to-date or
// its own rebuild, a run that waits says so, a lock left by a run that died
// does not stop the next, and one a live run holds is waited for
// (concurrent).
//
// Limits: marker times in milliseconds around one start. Five lock modes on
// one repo. A lock left on another machine is not judged.
package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

type markerCase struct {
	Before, After *int64 // ms since 2026-01-01, nil for no marker
	Start         int64
}

func markerModel(c markerCase) goracle.Trace[bool] {
	ok := c.After != nil && (c.Before == nil || *c.After != *c.Before) && *c.After >= c.Start-c.Start%1000
	return goracle.Trace[bool]{{Checkpoint: "counts", Value: ok}}
}

var markerEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func markerDriver(c markerCase, r *goracle.Recorder[bool]) error {
	at := func(ms *int64) *time.Time {
		if ms == nil {
			return nil
		}
		t := markerEpoch.Add(time.Duration(*ms) * time.Millisecond)
		return &t
	}
	if c.After != nil && *c.After < c.Start && *c.After >= c.Start-c.Start%1000 {
		r.Reach("a marker earlier in the start's own second")
	}
	r.Observe("counts", markerWritten(at(c.Before), at(c.After), *at(&c.Start)))
	return nil
}

func ms(v int64) *int64 { return &v }

var snapshotMarker = goracle.Property[markerCase, bool]{
	ID: "bench-snapshot.marker",
	Law: goracle.Law{Name: "marker",
		Statement: "For every pnpm marker and command start, the marker counts as the command's exactly when the command left it new or with another time than before, and that time falls in the start's own second or later, since some file systems keep whole seconds.",
		Authority: "setup.go markerWritten doc. docs/bug-search.md, Setup time limits. Upstream decision (Kyle Mathews, 2026-11-25): the whole-second rule is judged as a law.",
		Limits:    "Times in milliseconds of 2026 and 2027. The file's time comes from the file system in bench-snapshot.setup."},
	Owns: []string{"setup.go#markerWritten"},
	Cases: []goracle.Case[markerCase]{
		{Name: "same second, earlier", History: markerCase{After: ms(5_000_100), Start: 5_000_900}, Enters: []string{"a marker earlier in the start's own second"}},
		{Name: "untouched", History: markerCase{Before: ms(10), After: ms(10), Start: 5}},
		{Name: "the second before", History: markerCase{After: ms(4_999_999), Start: 5_000_001}},
	},
	Generate: func(t *goracle.Tape) markerCase {
		start := int64(t.Intn(2*365*86400)) * 1000
		start += int64(t.Intn(1000))
		pick := func() *int64 {
			switch t.Intn(5) {
			case 0:
				return nil
			case 1:
				return ms(start - start%1000 + int64(t.Intn(1000)))
			case 2:
				return ms(start - 1 - int64(t.Intn(3000)))
			default:
				return ms(start + int64(t.Intn(3000)))
			}
		}
		c := markerCase{Start: start, Before: pick(), After: pick()}
		if t.Intn(4) == 0 {
			c.After = c.Before
		}
		return c
	},
	Runs: 200, Seeds: []uint64{20261125},
	Measured: []string{"a marker earlier in the start's own second"},
	Model:    markerModel, Driver: markerDriver,
	Calibrations: []goracle.Calibration[markerCase, bool]{{Name: "the millisecond rule", Case: "same second, earlier", Law: "marker", Corrupt: func(tr goracle.Trace[bool]) goracle.Trace[bool] {
		tr[0].Value = false
		return tr
	}}},
}

var concModes = []string{"two at once", "one after the other", "a dead run's lock", "this process's stale lock", "a live run's lock"}

type snapConcSeen struct {
	Statuses []string
	Waited   int
	Intact   bool
}

func snapConcModel(m int) goracle.Trace[snapConcSeen] {
	s := snapConcSeen{Statuses: []string{"created", "up-to-date"}, Intact: true}
	switch m {
	case 0:
		s.Waited = 1
	case 2, 3:
		s.Statuses = []string{"created"}
	case 4:
		s.Statuses, s.Waited = []string{"created"}, 1
	}
	return goracle.Trace[snapConcSeen]{{Checkpoint: "runs", Value: s}}
}

func snapConcDriver(m int, r *goracle.Recorder[snapConcSeen]) error {
	r.Reach(concModes[m])
	dir, err := os.MkdirTemp("", "snap-conc-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	up := filepath.Join(dir, "up")
	shas, err := upstreamRepo(up, []upFile{{Path: "a.txt", Text: "a"}})
	if err != nil {
		return err
	}
	cache, gate := filepath.Join(dir, "cache"), filepath.Join(dir, "go")
	repo := snapRepo(cache, up, shas[0], fmt.Sprintf(`while [ ! -f %q ]; do sleep 0.02; done`, gate))
	var mu sync.Mutex
	var statuses []string
	waited := 0
	waiting := make(chan struct{}, 2)
	run := func() error {
		o := snapOpts(cache, false)
		o.Log = func(s string) {
			if strings.Contains(s, "waiting for another snapshot run") {
				mu.Lock()
				waited++
				mu.Unlock()
				waiting <- struct{}{}
			}
		}
		st, err := Snapshot(repo, o)
		mu.Lock()
		statuses = append(statuses, string(st))
		mu.Unlock()
		return err
	}
	lock := filepath.Join(cache, "locks", "alpha.snapshot.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		return err
	}
	errs := make(chan error, 2)
	switch m {
	case 0:
		go func() { errs <- run() }()
		go func() { errs <- run() }()
		<-waiting
		err = errorsJoin(os.WriteFile(gate, nil, 0o644), <-errs, <-errs)
	case 1:
		err = errorsJoin(os.WriteFile(gate, nil, 0o644), run(), run())
	case 2, 3:
		holder := fmt.Sprintf("%d %s", os.Getpid(), "another-mark")
		if m == 2 {
			dead := exec.Command("true")
			_ = dead.Run()
			holder = fmt.Sprintf("%d x", dead.Process.Pid)
		}
		err = errorsJoin(os.WriteFile(lock, []byte(holder), 0o644), os.WriteFile(gate, nil, 0o644), run())
	case 4:
		live := exec.Command("sleep", "30")
		if err := live.Start(); err != nil {
			return err
		}
		defer func() { _ = live.Process.Kill(); _ = live.Wait() }()
		if err := os.WriteFile(lock, []byte(fmt.Sprintf("%d x", live.Process.Pid)), 0o644); err != nil {
			return err
		}
		go func() { errs <- run() }()
		<-waiting
		err = errorsJoin(os.WriteFile(gate, nil, 0o644), os.Remove(lock), <-errs)
	}
	if err != nil {
		return err
	}
	_, intactErr := assertSnapshotIntact(repo)
	slices.Sort(statuses)
	r.Observe("runs", snapConcSeen{Statuses: statuses, Waited: waited, Intact: intactErr == nil})
	return nil
}

var snapshotConcurrent = goracle.Property[int, snapConcSeen]{
	ID: "bench-snapshot.concurrent",
	Law: goracle.Law{Name: "concurrent",
		Statement: "For every two snapshot runs of one repo, concurrent or not, the snapshot each leaves is one complete, sealed build, and each sees either up-to-date or its own rebuild, never a half-built snapshot, a run that waits says so, a lock left by a run that died does not stop the next (one naming this very process included, when no run of it holds it), and one a live run holds is waited for.",
		Authority: "snapshot.go lockRepo doc (waiting while a live run holds it, saying so once, taking over a lock whose holder is gone) and lockMark. Upstream decision (Kyle Mathews, 2026-11-24), bench-snapshot.concurrent.",
		Limits:    "Two runs in one process with the same url, cutoff and setup. The overlap is made with a setup that waits on a file the driver writes once the second run said it waits. A lock left on another machine is not judged."},
	Owns:  []string{"snapshot.go#lockRepo", "snapshot.go#Snapshot"},
	Label: func(m int) string { return concModes[m] },
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, n := range concModes {
			cs = append(cs, goracle.Case[int]{Name: n, History: i, Enters: []string{n}})
		}
		return cs
	}(),
	States: concModes,
	Model:  snapConcModel, Driver: snapConcDriver,
	Calibrations: []goracle.Calibration[int, snapConcSeen]{{Name: "a second build over the first", Case: "two at once", Law: "concurrent", Corrupt: func(tr goracle.Trace[snapConcSeen]) goracle.Trace[snapConcSeen] {
		tr[0].Value.Statuses = []string{"created", "created"}
		return tr
	}}},
}

func TestBenchSnapshotMarker(t *testing.T)     { snapshotMarker.Run(t) }
func TestBenchSnapshotConcurrent(t *testing.T) { snapshotConcurrent.Run(t) }
