package bugsearch

import (
	"strings"
	"testing"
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
