package reuse

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Stopped is the code of a check that a stop ended before it began its
// ending, so that it wrote nothing more. The daemon sends no code for such a
// check.
const Stopped = -1

// Dispatch runs a check through the daemon of the package in directory pkg
// (absolute), starting one when none runs, and returns the check's exit code.
// args are the CLI's arguments, with --out naming the run's directory, so the
// daemon writes where a cold run would. The daemon's standard output and
// error go to stdout and stderr as they arrive.
//
// When no daemon can take the check (none starts, or it refuses, or it dies,
// or it sends nothing for the silence bound, in which case it is killed so it
// writes nothing more), Dispatch notes why on stderr and returns cold(), the
// check without the daemon. When ctx ends first, the daemon drops the check,
// and Dispatch returns Stopped once that check has ended, unless the check
// had begun its ending, whose code stands.
func Dispatch(ctx context.Context, pkg string, args []string, stdout, stderr io.Writer, cold func() int) int {
	st, err := stateOf(pkg)
	o := outcome{kind: unserved, why: "this platform has no daemon support"}
	if err != nil {
		o.why = err.Error()
	} else if daemonSupported {
		o = st.dispatch(ctx, args, stdout, stderr)
	}
	if o.kind == served {
		return o.code
	}
	if ctx.Err() != nil {
		return Stopped
	}
	note(stderr, "%s; this check runs cold", o.why)
	return cold()
}

// Stop stops the daemon of the package in directory pkg after its running
// check, if one runs, and returns once it has released the store, its
// socket, and its lock. It notes what it did on w, and returns an error only
// for a stop that did not complete.
func Stop(pkg string, w io.Writer) error {
	st, err := stateOf(pkg)
	if err != nil {
		return err
	}
	return st.stop(w)
}

// dispatch asks the daemon to run the check, starting a fresh daemon in place
// of one that closes or runs other code.
func (st state) dispatch(ctx context.Context, args []string, stdout, stderr io.Writer) outcome {
	code, err := codeIdentity()
	if err != nil {
		return outcome{kind: unserved, why: err.Error()}
	}
	dir, err := os.Getwd()
	if err != nil {
		return outcome{kind: unserved, why: err.Error()}
	}
	req := request{Code: code, Package: st.pkg, Args: args, Env: os.Environ(), Dir: dir}
	var o outcome
	for range 3 {
		if o = st.ask(ctx, req, stdout, stderr); o.kind != retry || ctx.Err() != nil {
			return o
		}
	}
	o.kind = unserved
	return o
}

type outcomeKind int

const (
	served   outcomeKind = iota // the daemon ran the check
	retry                       // no check began; a fresh daemon may take it
	unserved                    // the client runs the check itself
)

type outcome struct {
	kind outcomeKind
	code int
	why  string
}

// ask sends one request and relays the daemon's frames until the run ends.
// When ctx ends, it closes its side of the connection for writing, which
// tells the daemon to drop the check, and relays on until the daemon's check
// has ended. So the caller keeps its claim on the run's directory while the
// check could still write there, as upstream's client waits for its stop
// (index.mjs lines 609 to 638).
func (st state) ask(ctx context.Context, req request, stdout, stderr io.Writer) outcome {
	c, err := st.connect(true)
	if err != nil {
		return outcome{kind: unserved, why: err.Error()}
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.(*net.UnixConn).CloseWrite() })()
	body, err := json.Marshal(req)
	if err == nil {
		err = writeFrame(c, kindRequest, body)
	}
	if err != nil {
		return outcome{kind: retry, why: err.Error()}
	}
	r := bufio.NewReader(c)
	pid, started := 0, false
	for {
		c.SetReadDeadline(time.Now().Add(silence))
		kind, body, err := readFrame(r)
		var nerr net.Error
		switch {
		case errors.As(err, &nerr) && nerr.Timeout():
			if pid > 0 {
				killTree(pid)
				st.waitGone()
				st.clearStale()
			}
			return outcome{kind: unserved, why: fmt.Sprintf("the package's daemon sent nothing for %.0f s", silence.Seconds())}
		case err != nil && !started:
			return outcome{kind: retry, why: "the daemon closed the connection before the check began"}
		case err != nil:
			return outcome{kind: unserved, why: "the daemon ended during the check" + st.logTail()}
		}
		switch kind {
		case kindHello:
			pid, _ = strconv.Atoi(string(body))
		case kindStart:
			started = true
		case kindStdout:
			stdout.Write(body)
		case kindStderr:
			stderr.Write(body)
		case kindExit:
			code, _ := strconv.Atoi(string(body))
			return outcome{kind: served, code: code}
		case kindRefuse:
			why := string(body)
			if why == refuseClosing || why == refuseCode {
				st.waitGone()
				return outcome{kind: retry, why: why}
			}
			return outcome{kind: unserved, why: why}
		}
	}
}

// connect reaches the package's daemon. With spawn it starts one when none
// holds the lock; without, it waits only for a daemon that holds it.
func (st state) connect(spawn bool) (net.Conn, error) {
	var startup *os.File
	var exited <-chan struct{}
	deadline := time.Now().Add(startWait)
	for {
		c, err := st.dial()
		if err == nil || errors.Is(err, errNotOurs) {
			return c, err
		}
		if startup == nil {
			if spawn {
				if err := st.prepare(); err != nil {
					return nil, err
				}
			}
			startup, err = tryLock(st.path("startup.lock"))
			if !spawn && os.IsNotExist(err) {
				return nil, errAbsent
			}
			if err != nil {
				return nil, err
			}
			if startup != nil {
				defer startup.Close()
			}
		}
		if startup != nil && !st.lockHeld() {
			switch {
			case !spawn:
				return nil, errAbsent
			case exited == nil:
				if exited, err = st.spawn(); err != nil {
					return nil, err
				}
			case isClosed(exited):
				return nil, errors.New("the daemon exited before it listened" + st.logTail())
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("no daemon answered within %s%s", startWait, st.logTail())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

var (
	errAbsent  = errors.New("no daemon runs")
	errNotOurs = errors.New("not this user's")
)

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// dial connects to the socket the daemon's address file names.
func (st state) dial() (net.Conn, error) {
	b, err := os.ReadFile(st.path("daemon.addr"))
	if err != nil {
		return nil, err
	}
	socket := string(b)
	if err := checkSocket(socket); err != nil {
		return nil, err
	}
	return net.DialTimeout("unix", socket, time.Second)
}

// lockHeld reports whether a daemon holds the package's lock, by trying it.
func (st state) lockHeld() bool {
	if _, err := os.Stat(st.dir); err != nil {
		return false
	}
	lock, err := tryLock(st.path("daemon.lock"))
	if lock != nil {
		lock.Close()
	}
	return lock == nil && err == nil
}

// waitGone waits up to startWait for the daemon to release its lock.
func (st state) waitGone() bool {
	for deadline := time.Now().Add(startWait); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if !st.lockHeld() {
			return true
		}
	}
	return false
}

// clearStale removes the socket and address a dead daemon left. It holds the
// lock meanwhile, as a daemon does, so it never removes a live daemon's.
func (st state) clearStale() {
	lock, _ := tryLock(st.path("daemon.lock"))
	if lock == nil {
		return
	}
	defer lock.Close()
	if b, err := os.ReadFile(st.path("daemon.addr")); err == nil {
		os.Remove(string(b))
	}
	os.Remove(st.path("daemon.addr"))
}

// spawn starts this executable as the package's daemon, detached, with this
// process's environment. The returned channel closes when it exits.
func (st state) spawn() (<-chan struct{}, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	name := st.path("daemon.log")
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if info, err := os.Stat(name); err == nil && info.Size() > 1<<20 {
		flags |= os.O_TRUNC
	}
	logFile, err := os.OpenFile(name, flags, 0o600)
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), daemonEnv+"="+st.pkg)
	cmd.Dir = st.dir
	cmd.Stdout, cmd.Stderr = logFile, logFile
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	return exited, nil
}

// stop asks the daemon to stop and waits until it has released its lock.
func (st state) stop(w io.Writer) error {
	if !daemonSupported {
		note(w, "no daemon runs for %s", st.pkg)
		return nil
	}
	c, err := st.connect(false)
	if errors.Is(err, errAbsent) {
		note(w, "no daemon runs for %s", st.pkg)
		return nil
	}
	if err != nil {
		return err
	}
	defer c.Close()
	body, _ := json.Marshal(request{Stop: true, Package: st.pkg})
	if err := writeFrame(c, kindRequest, body); err == nil {
		r := bufio.NewReader(c)
		pid := 0
		for {
			c.SetReadDeadline(time.Now().Add(silence))
			kind, body, err := readFrame(r)
			var nerr net.Error
			if errors.As(err, &nerr) && nerr.Timeout() && pid > 0 {
				killTree(pid)
				st.waitGone()
				st.clearStale()
			}
			if err != nil || kind == kindStopped {
				break
			}
			if kind == kindHello {
				pid, _ = strconv.Atoi(string(body))
			}
		}
	}
	if !st.waitGone() {
		return fmt.Errorf("the daemon of %s did not stop within %s", st.pkg, startWait)
	}
	note(w, "stopped the daemon for %s", st.pkg)
	return nil
}

// logTail is the end of the daemon's log, for an error that names no cause.
func (st state) logTail() string {
	b, err := os.ReadFile(st.path("daemon.log"))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(bytes.TrimSpace(b)), "\n")
	return "; the daemon log ends:\n" + strings.Join(lines[max(0, len(lines)-10):], "\n")
}

// note writes a note line of the gap check's stream.
func note(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, "goracle gaps: note "+format+"\n", args...)
}
