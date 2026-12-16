package bugsearch

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// A lone pnpm install that runs past its limit counts as done only when it
// wrote its marker. The decision takes the run's end as data, so no real
// limit has to race the process.
func TestPnpmTimeoutNeedsFreshMarker(t *testing.T) {
	timedOut := RunResult{Code: -9, TimedOut: true, Stdout: "resolving\n"}
	for _, c := range []struct {
		command     string
		r           RunResult
		wroteMarker bool
		hang, fails bool
	}{
		{"pnpm install", timedOut, true, true, false},
		{"pnpm install", timedOut, false, false, true},
		{"npm install", timedOut, true, false, true},
		{"pnpm install && pnpm build", timedOut, true, false, true},
		{"pnpm install", RunResult{Code: 1}, true, false, true},
		{"pnpm install", RunResult{}, false, false, false},
	} {
		got := setupResult(c.command, c.r, c.wroteMarker)
		if got.PnpmHang != c.hang || got.failed() != c.fails {
			t.Errorf("%q %+v marker=%v: %+v", c.command, c.r, c.wroteMarker, got)
		}
	}
	long := setupResult("make", RunResult{Code: 2, Stdout: strings.Repeat("é", 3000), Stderr: strings.Repeat("x", 3000)}, false)
	if long.Output != strings.Repeat("é", 1000)+strings.Repeat("x", 3000) {
		t.Fatalf("output keeps %d code points, want the last 4000", len([]rune(long.Output)))
	}
}

// A limit counts whole milliseconds, rounded up as upstream's timers wait
// (proc.ts:58-69): a positive limit is never no limit, and a huge one
// never overflows into one.
func TestLimitRoundsUpToWholeMilliseconds(t *testing.T) {
	for sec, want := range map[float64]time.Duration{
		1e-10:  time.Millisecond,
		0.0004: time.Millisecond,
		1.0005: 1001 * time.Millisecond,
		900:    900 * time.Second,
		1e300:  math.MaxInt64,
	} {
		if got := limitOf(sec); got != want {
			t.Errorf("%g s: got %v, want %v", sec, got, want)
		}
	}
}

func TestTinySetupLimitStillStopsTheCommand(t *testing.T) {
	r, err := runSetupCommand(context.Background(), "sleep 1 && echo survived", t.TempDir(), 1e-10, os.Environ())
	if err != nil || !r.TimedOut || strings.Contains(r.Output, "survived") {
		t.Fatalf("%+v %v", r, err)
	}
}
