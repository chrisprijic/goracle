// Cleanup can remove stale addresses, but a live daemon keeps its socket.
//
//	Dispatch(pkg, args, false, run) // → starts a daemon for pkg
//	Dispatch(pkg, nil, true, run)   // → releases only that package
package reuse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type sessionRequest struct {
	Live   bool
	Client string
}

type sessionState struct {
	Locked, Address, Socket, SameProcess, Isolated bool
}

func TestSessionOwnership(t *testing.T) {
	p := g.Property[sessionRequest, sessionState]{
		ID:   "session-ownership",
		Owns: []string{"client.go#state.lockHeld", "client.go#state.clearStale", "store.go#stateOf"},
		Law: g.Law{
			Name:      "owner",
			Statement: "Stale cleanup preserves a serving daemon and removes abandoned endpoints. The client sees only its own environment.",
			Authority: "state.clearStale, Dispatch and docs/reuse.md",
			Limits:    "A child daemon and a second package with a stale address under a shared cache root. No PID guessing or denied permissions.",
		},
		Cases: []g.Case[sessionRequest]{
			{Name: "serving", History: sessionRequest{true, "first"}},
			{Name: "abandoned", History: sessionRequest{false, "other"}},
			{Name: "next", History: sessionRequest{true, "second"}},
		},
		Model: func(h sessionRequest) g.Trace[sessionState] {
			return g.Trace[sessionState]{{Checkpoint: "clean", Value: sessionState{h.Live, h.Live, h.Live, h.Live, h.Live}}}
		},
		Driver: sessionDriver(t),
		Calibrations: []g.Calibration[sessionRequest, sessionState]{
			{Name: "unlink live socket", Case: "serving", Law: "owner", Corrupt: func(t g.Trace[sessionState]) g.Trace[sessionState] { t[0].Value.Socket = false; return t }},
			{Name: "retain stale address", Case: "abandoned", Law: "owner", Corrupt: func(t g.Trace[sessionState]) g.Trace[sessionState] { t[0].Value.Address = true; return t }},
			{Name: "client leak", Case: "next", Law: "owner", Corrupt: func(t g.Trace[sessionState]) g.Trace[sessionState] { t[0].Value.Isolated = false; return t }},
		},
	}
	p.Run(t)
}

func sessionDriver(t *testing.T) func(sessionRequest, *g.Recorder[sessionState]) error {
	t.Helper()
	t.Setenv("DEMO_LEAK", "fresh")
	c := newCLI(t)
	first := c.run("daemon", nil, "--pid", "--setenv", "DEMO_LEAK=dirty")
	pid := daemonPID(t, first.stdout)
	if pid == first.pid {
		t.Fatal("daemon fell back to cold")
	}
	live := c.state()
	address, err := os.ReadFile(live.path("daemon.addr"))
	if err != nil {
		t.Fatal(err)
	}
	stale, err := stateOf(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if stale.dir == live.dir {
		t.Fatal("two packages share an address")
	}
	stalePath := filepath.Join(t.TempDir(), "old.sock")
	return func(h sessionRequest, r *g.Recorder[sessionState]) error {
		st, socket := live, string(address)
		if !h.Live {
			st, socket = stale, stalePath
			mustWrite(t, st.path("daemon.addr"), socket)
			mustWrite(t, socket, "stale")
		}
		got := sessionState{Locked: st.lockHeld()}
		st.clearStale()
		b, err := os.ReadFile(st.path("daemon.addr"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		got.Address = string(b) == socket
		_, err = os.Lstat(socket)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		got.Socket = err == nil
		if h.Live && got.Socket && got.Address {
			o := c.run("daemon", []string{"DEMO_CLIENT=" + h.Client}, "--env", "DEMO_CLIENT,DEMO_LEAK", "--pid")
			if o.code != 0 {
				return fmt.Errorf("request: %s", o.stderr)
			}
			got.SameProcess = daemonPID(t, o.stdout) == pid
			got.Isolated = strings.Contains(o.stdout, "DEMO_CLIENT="+h.Client+"\nDEMO_LEAK=fresh\n")
		}
		r.Observe("clean", got)
		return nil
	}
}

func TestDaemonIdentity(t *testing.T) {
	p := g.Property[[]string, []int]{
		ID:   "daemon-identity",
		Owns: []string{"client.go#state.dispatch", "client.go#state.connect"},
		Law:  g.Law{Name: "replacement", Statement: "Consecutive clients of one package share a daemon until the CLI code changes. Returning to an older version also starts a new daemon.", Authority: "docs/reuse.md, Dispatch and TestDaemonOfOtherCodeIsReplaced", Limits: "Sequential requests to one package, with simulated CLI code identities."},
		Cases: []g.Case[[]string]{
			{Name: "upgrade and revert", History: []string{"one", "one", "two", "two", "one"}},
			{Name: "same code", History: []string{"one", "one", "one"}},
		},
		Model: func(versions []string) g.Trace[[]int] {
			var expected []int
			version := 0
			for i, v := range versions {
				if i > 0 && v != versions[i-1] {
					version++
				}
				expected = append(expected, version)
			}
			return g.Trace[[]int]{{Checkpoint: "clients", Value: expected}}
		},
		Driver: func(versions []string, r *g.Recorder[[]int]) error {
			c := newCLI(t)
			processes := map[int]int{}
			var got []int
			for _, version := range versions {
				o := c.run("daemon", []string{"REUSE_TEST_CODE=" + version}, "--pid")
				if o.code != 0 {
					return fmt.Errorf("request failed: %s", o.stderr)
				}
				pid := daemonPID(t, o.stdout)
				if pid == o.pid {
					return fmt.Errorf("cold fallback: %s", o.stderr)
				}
				if _, ok := processes[pid]; !ok {
					processes[pid] = len(processes)
				}
				got = append(got, processes[pid])
			}
			r.Observe("clients", got)
			return nil
		},
		Calibrations: []g.Calibration[[]string, []int]{
			{Name: "old code retained", Case: "upgrade and revert", Law: "replacement", Corrupt: func(t g.Trace[[]int]) g.Trace[[]int] { t[0].Value[2] = 0; return t }},
			{Name: "extra process", Case: "same code", Law: "replacement", Corrupt: func(t g.Trace[[]int]) g.Trace[[]int] { t[0].Value[1] = 1; return t }},
		},
	}
	p.Run(t)
}
