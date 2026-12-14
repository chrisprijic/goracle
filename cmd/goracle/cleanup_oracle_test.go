// Replay must stop its child and remove its witness directory on SIGTERM.
// The law covers request.run in replay.go and the Unix process group.
//
//	goracle replay case_test.go // → one completed witness and no scratch
//	goracle replay case_test.go // → failure and no scratch when terminated
//
// A failed replay alone proves little. The same test must succeed without
// a signal. A separate connection from the test process stays open if only
// its go command dies. The driver signals the CLI once the test connects.
// A child that finishes sends a byte. A stopped child closes without one.
// The law covers POSIX after child startup, with no other clients.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	g "github.com/chrisprijic/goracle"
)

type replayExit struct{ Failed, Clean, Finished bool }

func TestReplayCleanup(t *testing.T) {
	p := g.Property[bool, replayExit]{
		ID:    "replay-cleanup",
		Owns:  []string{"replay.go#request.run"},
		Law:   g.Law{Name: "cleanup", Statement: "SIGTERM stops the test and fails replay. Both a completed replay and a stopped one remove scratch.", Authority: "Chris Prijic and upstream oracle-replay-command.test.ts, cleanup", Limits: "POSIX after the child starts."},
		Cases: []g.Case[bool]{{Name: "normal"}, {Name: "in flight", History: true}},
		Model: func(stop bool) g.Trace[replayExit] {
			return g.Trace[replayExit]{{Checkpoint: "exit", Value: replayExit{Failed: stop, Clean: true, Finished: !stop}}}
		},
		Driver: cleanupDriver(t),
		Calibrations: []g.Calibration[bool, replayExit]{
			{Name: "abandoned directory", Case: "in flight", Law: "cleanup", Corrupt: func(t g.Trace[replayExit]) g.Trace[replayExit] { t[0].Value.Clean = false; return t }},
			{Name: "detached child", Case: "in flight", Law: "cleanup", Corrupt: func(t g.Trace[replayExit]) g.Trace[replayExit] { t[0].Value.Finished = true; return t }},
		},
	}
	p.Run(t)
}

const waitingTest = `package interrupted

import (
 "net"
 "os"
 "testing"
 "time"
 g "github.com/chrisprijic/goracle"
)

func TestWaiting(t *testing.T) {
 c,err:=net.Dial("tcp",os.Getenv("TEST_LISTENER"))
 if err!=nil{t.Fatal(err)}
 defer c.Close()
 if os.Getenv("HOLD_TEST")=="true"{time.Sleep(2*time.Second)}
 if _,err:=c.Write([]byte{1});err!=nil{t.Fatal(err)}
 p:=g.Property[int,int]{
  ID:"waiting",Owns:[]string{"value.go"},Law:g.Law{Name:"value"},
  Cases:[]g.Case[int]{{Name:"input",History:7}},
  Driver:func(_ int,r *g.Recorder[int])error{r.Observe("result",Value());return nil},
  Model:func(n int)g.Trace[int]{return g.Trace[int]{{Checkpoint:"result",Value:n}}},
 }
 p.Run(t)
}`

func cleanupDriver(t *testing.T) func(bool, *g.Recorder[replayExit]) error {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for file, body := range map[string]string{
		"go.mod":       "module example.com/interrupted\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => \"" + root + "\"\n",
		"value.go":     "package interrupted\nfunc Value() int { return 7 }\n",
		"case_test.go": waitingTest,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return func(stop bool, r *g.Recorder[replayExit]) error {
		tmp := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return err
		}
		defer listener.Close()
		deadline, _ := ctx.Deadline()
		if err := listener.SetDeadline(deadline); err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, bin, "replay", "--env-prefix", "SHOP", "case_test.go")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp, "GOWORK=off", "SHOP_PROPERTY=waiting", "SHOP_SEED=42", "SHOP_PATH=0", "TEST_LISTENER="+listener.Addr().String(), fmt.Sprintf("HOLD_TEST=%t", stop))
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Start(); err != nil {
			return err
		}
		conn, err := listener.Accept()
		if err != nil {
			cancel()
			_ = cmd.Wait()
			return fmt.Errorf("%w: %s", err, output.String())
		}
		defer conn.Close()
		if stop {
			err = cmd.Process.Signal(syscall.SIGTERM)
		}
		_ = conn.SetReadDeadline(deadline)
		var b [1]byte
		n, readErr := conn.Read(b[:])
		exit := cmd.Wait()
		if err != nil || ctx.Err() != nil || readErr != nil && !errors.Is(readErr, io.EOF) {
			return fmt.Errorf("signal=%v read=%v context=%v: %s", err, readErr, ctx.Err(), output.String())
		}
		files, err := os.ReadDir(tmp)
		if err != nil {
			return err
		}
		got := replayExit{Failed: exit != nil, Clean: true, Finished: n == 1}
		for _, file := range files {
			if strings.HasPrefix(file.Name(), "oracle-replay-") {
				got.Clean = false
			}
		}
		r.Observe("exit", got)
		return nil
	}
}
