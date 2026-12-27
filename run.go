package goracle

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/route"
)

// Declaration is what Run collects: a ResolvedProperty, so also a Property,
// or a Custom, or a non-nil pointer to one. Run rejects a nil interface and
// a typed nil pointer before any call, and a struct that embeds a property,
// whose promoted method would otherwise satisfy this interface.
type Declaration interface {
	collect(c *collection, as reflect.Type) (*registration, error)
}

// Run collects declarations under the zero Config. It checks every
// declaration and reports the first problem of each before any unit runs,
// then registers one subtest per declaration ID, with one subtest per unit.
// Call it from the test's own goroutine, never inside a unit. A test may
// call Run more than once, and independent tests may call t.Parallel.
//
// The goracle command steers Run through its variables. With
// GORACLE_TARGET_FILE set, a Run called from another test file does
// nothing, and each unit that runs carries the test attribute
// GORACLE_TARGET_FILE, which go test -json reports, so the command can
// tell the file's units from other tests. With GORACLE_MANIFEST set, Run
// appends one JSON line per declaration to that file, checks every
// declaration as usual and registers no subtest. With
// GORACLE_EVIDENCE_DIR set, each unit writes its evidence record there.
// With <prefix>_REPLAY_WITNESS set, a unit that a path or token replay
// selects appends one witness line to that file once it has judged its
// history in time.
func Run(t *testing.T, declarations ...Declaration) {
	t.Helper()
	Config{}.run(t, callerFile(t), declarations)
}

// Run collects declarations under this configuration, with the replay
// selection read from the process environment, as the package-level Run
// does.
func (c Config) Run(t *testing.T, declarations ...Declaration) {
	t.Helper()
	c.run(t, callerFile(t), declarations)
}

// collection is one Run call: its test, the test file it was called from,
// the prefix its Config reads outside the goracle command, its snapshot of
// the configuration, and the final names of the IDs it checked so far.
type collection struct {
	t            *testing.T
	file, prefix string
	config       RunConfig
	ids          map[string]string
}

// registration is one checked declaration, its units in order, and the
// part of their evidence records that the declaration decides.
type registration struct {
	id string
	// test is the declaration's own subtest, once it runs.
	test    *testing.T
	timeout time.Duration
	units   []unit
	record  evidence.Record
}

// unit is one subtest. raw is upstream's spelling, which UNIT matches.
type unit struct {
	raw   string
	route route.Route
	// run is the unit's body under the selection in force. Nil skips it.
	run func(t *testing.T, u *unitState) error
	// replay replays one history of a random unit's stream by path. Nil
	// for every other unit.
	replay func(t *testing.T, u *unitState) error
}

func (c Config) run(t *testing.T, file string, declarations []Declaration) {
	t.Helper()
	config, err := c.Read()
	if err != nil {
		t.Fatal(err)
	}
	if config.target != "" && config.target != file {
		return
	}
	col := &collection{t: t, file: file, prefix: cmp.Or(c.EnvPrefix, protocol.DefaultPrefix), config: config, ids: make(map[string]string)}
	var regs []*registration
	for _, d := range declarations {
		if v := reflect.ValueOf(d); !v.IsValid() || v.Kind() == reflect.Pointer && v.IsNil() {
			t.Errorf("goracle: unknown declaration %T", d)
			continue
		}
		r, err := d.collect(col, reflect.TypeOf(d))
		if err != nil {
			t.Error(err)
			continue
		}
		regs = append(regs, r)
	}
	if len(regs) < len(declarations) {
		return
	}
	claim(t, col.ids)
	if config.manifest != "" {
		return
	}
	for _, r := range regs {
		t.Run(subname(r.id), func(t *testing.T) {
			t.Helper()
			r.test = t
			named(t, r.id)
			// A custom failure's Rerun line selects this subtest, so it names
			// the file too, for a test declared in another file.
			if config.target != "" {
				t.Attr(string(protocol.TargetFile), config.target)
			}
			for _, u := range r.units {
				t.Run(subname(u.raw), func(t *testing.T) {
					t.Helper()
					named(t, u.raw)
					if u.run == nil {
						t.Skip("goracle: the replay selects another unit")
					}
					if config.target != "" {
						t.Attr(string(protocol.TargetFile), config.target)
					}
					if err := col.runUnit(t, r, u); err != nil {
						t.Error(err)
					}
				})
			}
		})
	}
}

// named fails t when Go named it other than final(raw), because a subtest
// of the same test took that name first. A printed command would then
// select that other subtest.
func named(t *testing.T, raw string) {
	t.Helper()
	name := t.Name()
	if got := name[strings.LastIndexByte(name, '/')+1:]; got != final(raw) {
		t.Fatalf("%s ran as the subtest %s, not %s: a subtest of the same test took its name first", raw, got, final(raw))
	}
}

// packageDir is where go test starts the binary. A test may leave it.
var packageDir, _ = os.Getwd()

// callerFile is the test file nearest the Run call, as a printed command
// names it. A subtest that a helper outside a test file started has none on
// its stack, so it is the file that declares the test. A build with
// -trimpath records a file by its import path, so it is found by its base
// name in the package's directory.
func callerFile(t *testing.T) string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	f, more := frames.Next()
	path := f.File
	for more && !strings.HasSuffix(f.File, "_test.go") {
		f, more = frames.Next()
	}
	if strings.HasSuffix(f.File, "_test.go") {
		path = f.File
	} else {
		root, _, _ := strings.Cut(t.Name(), "/")
		files, _ := os.ReadDir(packageDir)
		for _, file := range files {
			if !strings.HasSuffix(file.Name(), "_test.go") {
				continue
			}
			name := filepath.Join(packageDir, file.Name())
			if src, err := os.ReadFile(name); err == nil && bytes.Contains(src, []byte("\nfunc "+root+"(")) {
				path = name
				break
			}
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(packageDir, filepath.Base(path))
	}
	return evidence.TestFile(path)
}
