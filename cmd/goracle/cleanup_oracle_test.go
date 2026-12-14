// A stopped replay cannot leave a completed witness behind. The cleanup
// belongs to request.run in replay.go, including when go test is still busy.
//
//	goracle replay case_test.go // → fails and removes replay scratch on SIGTERM
//
// The test child announces readiness after replay creates its directory.
// The driver signals only the CLI, waits for exit, and inspects an isolated
// temporary root. A private child module bounds the test to POSIX processes.
package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	g "github.com/chrisprijic/goracle"
)

type replayExit struct{ Failed, Clean bool }

func TestReplayCleanup(t *testing.T) {
	p := g.Property[string, replayExit]{
		ID:    "replay-cleanup",
		Owns:  []string{"replay.go#request.run"},
		Law:   g.Law{Name: "cleanup", Statement: "SIGTERM during replay causes failure and leaves no replay directory.", Authority: "Chris Prijic and upstream oracle-replay-command.test.ts, cleanup", Limits: "POSIX, after the child test starts."},
		Cases: []g.Case[string]{{Name: "in flight", History: "case_test.go"}},
		Model: func(string) g.Trace[replayExit] {
			return g.Trace[replayExit]{{Checkpoint: "exit", Value: replayExit{true, true}}}
		},
		Driver:       cleanupDriver(t),
		Calibrations: []g.Calibration[string, replayExit]{{Name: "abandoned directory", Case: "in flight", Law: "cleanup", Corrupt: func(t g.Trace[replayExit]) g.Trace[replayExit] { t[0].Value.Clean = false; return t }}},
	}
	p.Run(t)
}

func cleanupDriver(t *testing.T) func(string, *g.Recorder[replayExit]) error {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for file, body := range map[string]string{
		"go.mod": "module example.com/interrupted\n\ngo 1.26.0\n",
		"case_test.go": `package interrupted
import ("testing"; "time"; "fmt")
func TestWaiting(t *testing.T){ fmt.Println("started child"); time.Sleep(2*time.Second) }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return func(file string, r *g.Recorder[replayExit]) error {
		tmp := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, "replay", "--env-prefix", "SHOP", file)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "GOWORK=off", "SHOP_PROPERTY=waiting", "SHOP_SEED=42", "SHOP_PATH=0")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		scan := bufio.NewScanner(stdout)
		sent := false
		for scan.Scan() {
			if strings.TrimSpace(scan.Text()) == "started child" {
				sent = true
				err = cmd.Process.Signal(syscall.SIGTERM)
			}
		}
		exit := cmd.Wait()
		if !sent || err != nil || scan.Err() != nil || ctx.Err() != nil {
			return fmt.Errorf("replay child ready=%v signal=%v scan=%v context=%v: %s", sent, err, scan.Err(), ctx.Err(), stderr.String())
		}
		files, err := os.ReadDir(tmp)
		if err != nil {
			return err
		}
		got := replayExit{Failed: exit != nil, Clean: true}
		for _, file := range files {
			if strings.HasPrefix(file.Name(), "oracle-replay-") {
				got.Clean = false
			}
		}
		r.Observe("exit", got)
		return nil
	}
}
