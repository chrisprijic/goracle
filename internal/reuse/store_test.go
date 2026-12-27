package reuse

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/protocol"
)

func openStore(t *testing.T) (*Store, string) {
	t.Helper()
	t.Setenv(string(protocol.GapsCache), t.TempDir())
	pkg := t.TempDir()
	s, err := Open(t.Context(), pkg)
	if err != nil {
		t.Fatal(err)
	}
	return s, pkg
}

func TestStoreKeepsEntriesAcrossProcesses(t *testing.T) {
	c := newCLI(t)
	if o := c.run("cold", nil, "--store", c.pkg, "--put", "unit=evidence"); o.code != 0 {
		t.Fatalf("%+v", o)
	}
	s, err := Open(t.Context(), c.pkg)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Get("unit"); !ok || string(got) != "evidence" {
		t.Fatalf("got %q, %v", got, ok)
	}
	if _, ok := s.Get("other"); ok {
		t.Fatal("hit for a key never stored")
	}
}

func TestStoreMissesDamagedEntries(t *testing.T) {
	s, _ := openStore(t)
	if err := s.Put("other", []byte("other data")); err != nil {
		t.Fatal(err)
	}
	foreign, err := os.ReadFile(s.file(digest("other")))
	if err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func([]byte) []byte{
		"truncated":    func(b []byte) []byte { return b[:len(b)-1] },
		"extended":     func(b []byte) []byte { return append(b, '!') },
		"flipped byte": func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"no header":    func(b []byte) []byte { return b[len(entryMagic):] },
		"empty":        func([]byte) []byte { return nil },
		"another key":  func([]byte) []byte { return foreign },
	} {
		t.Run(name, func(t *testing.T) {
			if err := s.Put("unit", []byte("evidence data")); err != nil {
				t.Fatal(err)
			}
			file := s.file(digest("unit"))
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, damage(b), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, ok := s.Get("unit"); ok {
				t.Fatalf("damaged entry was a hit: %q", got)
			}
			if err := s.Put("unit", []byte("recomputed")); err != nil {
				t.Fatal(err)
			}
			if got, ok := s.Get("unit"); !ok || string(got) != "recomputed" {
				t.Fatalf("after Put: %q, %v", got, ok)
			}
		})
	}
}

// Writers in this process and in other processes replace one entry while
// readers read it. A hit is always some writer's whole value.
func TestStoreConcurrentWritersNeverTear(t *testing.T) {
	c := newCLI(t)
	s, err := Open(t.Context(), c.pkg)
	if err != nil {
		t.Fatal(err)
	}
	var procs []started
	for range 3 {
		procs = append(procs, c.start("cold", nil, "--store", c.pkg, "--hammer", "40"))
	}
	var wg sync.WaitGroup
	var stop atomic.Bool
	var hits atomic.Int64
	for i := range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; !stop.Load(); j++ {
				if err := s.Put("hammer", uniform(byte(i*31+j), 256<<10)); err != nil {
					t.Error(err)
					return
				}
			}
		}()
		go func() {
			defer wg.Done()
			for !stop.Load() {
				got, ok := s.Get("hammer")
				if !ok {
					continue
				}
				hits.Add(1)
				if len(got) != 256<<10 || !bytes.Equal(got, uniform(got[0], len(got))) {
					t.Errorf("torn read: %d bytes", len(got))
					return
				}
			}
		}()
	}
	for _, p := range procs {
		if o := c.wait(p); o.code != 0 {
			t.Errorf("writer process: %+v", o)
		}
	}
	stop.Store(true)
	wg.Wait()
	if hits.Load() == 0 {
		t.Fatal("no reader ever hit")
	}
}

func TestOpenPrunesUnusedEntriesOncePerDay(t *testing.T) {
	s, pkg := openStore(t)
	for _, k := range []string{"fresh", "old", "read"} {
		if err := s.Put(k, []byte(k)); err != nil {
			t.Fatal(err)
		}
	}
	temp := filepath.Join(filepath.Dir(s.file(digest("x"))), ".tmp-123")
	mustWrite(t, temp, "partial")
	age := func(name string, d time.Duration) {
		at := time.Now().Add(-d)
		if err := os.Chtimes(name, at, at); err != nil {
			t.Fatal(err)
		}
	}
	age(s.file(digest("old")), 15*24*time.Hour)
	age(temp, 2*time.Hour)
	if _, err := Open(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.file(digest("old"))); err != nil {
		t.Fatal("pruned within a day of the last sweep")
	}
	age(s.file(digest("read")), 15*24*time.Hour)
	if _, ok := s.Get("read"); !ok {
		t.Fatal("read entry missing")
	}
	age(filepath.Join(os.Getenv(string(protocol.GapsCache)), "pruned"), 25*time.Hour)
	if _, err := Open(t.Context(), pkg); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]bool{"fresh": true, "old": false, "read": true} {
		if _, ok := s.Get(k); ok != want {
			t.Errorf("%s: present %v, want %v", k, ok, want)
		}
	}
	if _, err := os.Stat(temp); err == nil {
		t.Error("a dead writer's temporary file survived")
	}
}

func TestStoreNeedsAbsolutePackage(t *testing.T) {
	if _, err := Open(t.Context(), "relative/"+strconv.Itoa(os.Getpid())); err == nil {
		t.Fatal("opened a store for a relative path")
	}
}
