package reuse

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// daemonEnv marks a process started to serve as a package's daemon. Its value
// is the package directory.
const daemonEnv = string(protocol.GapsDaemon)

// Timing of the daemon and its clients. Tests shorten them.
var (
	beatEvery = time.Second      // a daemon's beat to each waiting client
	silence   = 60 * time.Second // a client gives up on a daemon that sends nothing for this long
	startWait = 10 * time.Second // a client waits this long for a daemon to start, or to go
	idleAfter = 30 * time.Minute // a daemon with no request for this long exits
	drainWait = 2 * time.Second  // a run's output is read this long after it returns
)

// Frame kinds. A frame is its kind, its length as 4 big-endian bytes, and its
// body.
const (
	kindRequest = 'Q' // client: the request, as JSON
	kindHello   = 'H' // daemon: its process id
	kindStart   = 'A' // daemon: the run begins
	kindBeat    = 'B' // daemon: still working
	kindStdout  = 'O' // daemon: the run's standard output
	kindStderr  = 'E' // daemon: the run's standard error
	kindExit    = 'X' // daemon: the run's exit code
	kindRefuse  = 'R' // daemon: why it will not run the request
	kindStopped = 'S' // daemon: it stopped, as a stop request asked
	maxFrame    = 64 << 20
)

// Refusals that a fresh daemon resolves; any other refusal makes the client
// run the check itself.
const (
	refuseClosing = "the daemon is closing"
	refuseCode    = "the daemon runs other code"
)

// request is what a client asks of a package's daemon.
type request struct {
	Code    string // the client's codeIdentity
	Package string
	Stop    bool
	Args    []string
	Env     []string
	Dir     string
}

func writeFrame(w io.Writer, kind byte, body []byte) error {
	b := make([]byte, 5, 5+len(body))
	b[0] = kind
	binary.BigEndian.PutUint32(b[1:], uint32(len(body)))
	_, err := w.Write(append(b, body...))
	return err
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > maxFrame {
		return 0, nil, fmt.Errorf("a frame of %d bytes", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return head[0], body, nil
}

// ServeIfRequested serves as a package's daemon when Dispatch started this
// process for that, and reports whether it did. Call it first in main, before
// parsing flags, and return when it reports true. run is the check: it
// parses args, writes to stdout and stderr, and returns the exit code. The daemon
// calls it for one request at a time, in-process, with the client's
// environment, working directory, and standard streams. ctx ends when the
// client leaves, and run then stops and writes nothing more.
func ServeIfRequested(run func(ctx context.Context, args []string, stdout, stderr io.Writer) int) bool {
	pkg := os.Getenv(daemonEnv)
	if pkg == "" {
		return false
	}
	os.Unsetenv(daemonEnv)
	logger := log.New(os.Stderr, fmt.Sprintf("goracle gaps daemon %d: ", os.Getpid()), log.LstdFlags|log.Lmicroseconds)
	if err := serve(pkg, run, logger); err != nil {
		logger.Print(err)
	}
	return true
}

type daemon struct {
	st      state
	socket  string
	code    string
	run     func(context.Context, []string, io.Writer, io.Writer) int
	log     *log.Logger
	turn    chan struct{} // holds a token while a request runs
	done    chan struct{} // closed once the daemon closes
	once    sync.Once
	mu      sync.Mutex
	waiting int // requests queued or running
	idle    *time.Timer
	stops   []*peer       // clients that asked the daemon to stop
	stopped chan struct{} // closed once the socket, address, and lock are released
}

func serve(pkg string, run func(context.Context, []string, io.Writer, io.Writer) int, logger *log.Logger) error {
	st, err := stateOf(pkg)
	if err != nil {
		return err
	}
	code, err := codeIdentity()
	if err != nil {
		return err
	}
	if err := st.prepare(); err != nil {
		return err
	}
	lock, err := st.acquire()
	if lock == nil {
		if err == nil {
			logger.Print("another daemon serves ", st.pkg)
		}
		return err
	}
	release := sync.OnceFunc(func() { lock.Close() })
	defer release()
	// For a person who wants to know which process serves the package.
	if err := lock.Truncate(0); err != nil {
		return err
	}
	if _, err := lock.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		return err
	}
	dir, err := socketDir()
	if err != nil {
		return err
	}
	socket := filepath.Join(dir, digest(st.dir)[:16]+".sock")
	// A dead daemon's socket. This daemon holds the lock, so no live one owns it.
	os.Remove(socket)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err := writeAtomic(st.path("daemon.addr"), []byte(socket)); err != nil {
		return err
	}
	d := &daemon{
		st: st, socket: socket, code: code, run: run, log: logger,
		turn: make(chan struct{}, 1), done: make(chan struct{}), stopped: make(chan struct{}),
	}
	d.idle = time.AfterFunc(idleAfter, func() { d.close("idle for " + idleAfter.String()) })
	logger.Printf("serving %s on %s", st.pkg, socket)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go d.handle(c)
		}
	}()
	go d.watch()
	<-d.done
	d.idle.Stop()
	ln.Close()
	d.turn <- struct{}{} // the running request, if any, ends first
	if b, err := os.ReadFile(st.path("daemon.addr")); err == nil && string(b) == socket {
		os.Remove(st.path("daemon.addr"))
	}
	release()
	d.mu.Lock()
	for _, p := range d.stops {
		p.send(kindStopped, nil)
	}
	d.mu.Unlock()
	close(d.stopped)
	logger.Print("stopped")
	return nil
}

// acquire takes the package's daemon lock. It returns nil and no error when
// another daemon answers. A client's probe holds the lock for a moment, so a
// held lock is retried until startWait passes.
func (st state) acquire() (*os.File, error) {
	deadline := time.Now().Add(startWait)
	for {
		lock, err := tryLock(st.path("daemon.lock"))
		if lock != nil || err != nil {
			return lock, err
		}
		if c, err := st.dial(); err == nil {
			c.Close()
			return nil, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("the package's daemon lock stayed held and no daemon answered")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// close stops the daemon from taking requests. It shuts down once the running
// request ends.
func (d *daemon) close(why string) {
	d.once.Do(func() {
		d.log.Print("closing: ", why)
		close(d.done)
	})
}

func (d *daemon) closing() bool {
	select {
	case <-d.done:
		return true
	default:
		return false
	}
}

// watch closes a daemon that no client can reach: its socket was removed, or
// the address names another socket.
func (d *daemon) watch() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-d.done:
			return
		case <-t.C:
			b, err := os.ReadFile(d.st.path("daemon.addr"))
			if _, serr := os.Lstat(d.socket); serr != nil || err != nil || string(b) != d.socket {
				d.close("its socket or address is gone")
			}
		}
	}
}

func (d *daemon) handle(c net.Conn) {
	defer c.Close()
	p := &peer{conn: c}
	p.send(kindHello, []byte(strconv.Itoa(os.Getpid())))
	c.SetReadDeadline(time.Now().Add(startWait))
	r := bufio.NewReader(c)
	kind, body, err := readFrame(r)
	c.SetReadDeadline(time.Time{})
	var req request
	if err != nil || kind != kindRequest || json.Unmarshal(body, &req) != nil {
		return
	}
	// The client sends nothing after its request, so a read that ends means
	// it left: the check it asked for is dropped (daemon.mjs lines 24 to 28).
	ctx, left := context.WithCancel(context.Background())
	defer left()
	go func() {
		io.Copy(io.Discard, r)
		left()
	}()
	stopBeat := p.beat()
	defer stopBeat()
	switch {
	case req.Stop:
		d.mu.Lock()
		d.stops = append(d.stops, p)
		d.mu.Unlock()
		d.close("stopped by a request")
		<-d.stopped
		return
	case req.Code != d.code:
		p.send(kindRefuse, []byte(refuseCode))
		d.close("a client runs other code")
		return
	case req.Package != d.st.pkg:
		p.send(kindRefuse, []byte(fmt.Sprintf("the daemon serves %s, not %s", d.st.pkg, req.Package)))
		return
	}
	d.begin()
	defer d.end()
	select {
	case d.turn <- struct{}{}:
	case <-d.done:
		p.send(kindRefuse, []byte(refuseClosing))
		return
	case <-ctx.Done():
		d.log.Print("skipped a request whose client left")
		return
	}
	defer func() { <-d.turn }()
	// A request can wait while the daemon closes, or after its client left.
	if d.closing() {
		p.send(kindRefuse, []byte(refuseClosing))
		return
	}
	if ctx.Err() != nil {
		d.log.Print("skipped a request whose client left")
		return
	}
	code, ok := d.execute(ctx, p, req)
	if ok {
		p.send(kindExit, []byte(strconv.Itoa(code)))
	}
}

func (d *daemon) begin() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.waiting++
	d.idle.Stop()
}

func (d *daemon) end() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.waiting--; d.waiting == 0 && !d.closing() {
		d.idle.Reset(idleAfter)
	}
}

// execute runs one request under the client's environment, working
// directory, and standard streams. It holds the turn, so nothing else in the
// process runs a request meanwhile.
func (d *daemon) execute(ctx context.Context, p *peer, req request) (int, bool) {
	if err := os.Chdir(req.Dir); err != nil {
		p.send(kindRefuse, []byte(err.Error()))
		return 0, false
	}
	os.Clearenv()
	for _, kv := range req.Env {
		// Windows lists per-drive directories as "=C:=C:\dir", which cannot be set.
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			os.Setenv(k, v)
		}
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		p.send(kindRefuse, []byte(err.Error()))
		return 0, false
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		outR.Close()
		outW.Close()
		p.send(kindRefuse, []byte(err.Error()))
		return 0, false
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	outDone := p.pump(kindStdout, outR)
	errDone := p.pump(kindStderr, errR)
	p.send(kindStart, nil)
	d.log.Printf("running %q in %s", req.Args, req.Dir)
	code := d.call(ctx, req.Args, outW, errW)
	os.Stdout, os.Stderr = stdout, stderr
	outW.Close()
	errW.Close()
	drain(outR, outDone)
	drain(errR, errDone)
	if ctx.Err() != nil {
		d.log.Printf("dropped the check, whose client left")
		return 0, false
	}
	d.log.Printf("exit %d", code)
	return code, true
}

func (d *daemon) call(ctx context.Context, args []string, stdout, stderr *os.File) (code int) {
	defer func() {
		if v := recover(); v != nil {
			fmt.Fprintf(stderr, "panic: %v\n\n%s", v, debug.Stack())
			code = 2
			d.close("a run panicked")
		}
	}()
	return d.run(ctx, args, stdout, stderr)
}

// drain waits for a pump to read a pipe to its end. A process the run started
// and left running can hold the pipe open, so after drainWait the pipe is
// closed under it; its later writes fail, and reach no client.
func drain(r *os.File, done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(drainWait):
	}
	r.Close()
	select {
	case <-done:
	case <-time.After(drainWait):
	}
}

// peer is the daemon's side of one client's connection. Frames to it are
// written whole, one at a time. Once a write fails the client is gone, and
// every later frame is dropped.
type peer struct {
	mu   sync.Mutex
	conn net.Conn
	dead bool
}

func (p *peer) send(kind byte, body []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dead {
		return false
	}
	// A client that stops reading must not stall the run.
	p.conn.SetWriteDeadline(time.Now().Add(silence))
	if err := writeFrame(p.conn, kind, body); err != nil {
		p.dead = true
	}
	return !p.dead
}

// beat sends a beat every beatEvery until the returned function is called.
func (p *peer) beat() func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(beatEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				p.send(kindBeat, nil)
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

// pump forwards a pipe to the client as frames of one kind.
func (p *peer) pump(kind byte, r io.Reader) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				p.send(kind, buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return done
}
