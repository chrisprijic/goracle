package quota_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/chrisprijic/goracle"
	"go.uber.org/goleak"
	"go.uber.org/zap/zaptest"
)

// A registration counts whatever its arguments are, so these name
// properties the linter sees only by type, or not at all.

func TestTable(t *testing.T) {
	for _, p := range []goracle.Property[history, goracle.Trace]{spending} {
		t.Run(p.ID, func(t *testing.T) { goracle.Run(t, p) })
	}
}

var byID = map[string]goracle.Declaration{"spending": spending}

func TestByID(t *testing.T) { goracle.Run(t, byID["spending"]) }

var all = []goracle.Declaration{spending, resolved}

var quotaConfig = goracle.Config{EnvPrefix: "QUOTA"}

func TestAll(t *testing.T) { quotaConfig.Run(t, all...) }

// The linter cannot tell the type of a field, so a Run method that takes t
// registers.
func TestEachConfig(t *testing.T) {
	for _, c := range []struct {
		config   goracle.Config
		property goracle.Declaration
	}{{quotaConfig, spending}} {
		c.config.Run(t, c.property)
	}
}

func TestLocal(t *testing.T) {
	tb := t
	quotaConfig.Run(tb, spending)
}

func TestLocalConfig(t *testing.T) {
	config := goracle.Config{}
	config.Run(t, spending)
}

func FuzzByID(f *testing.F) { byHistory["spending"].Fuzz(f) }

var byHistory = map[string]goracle.Property[history, goracle.Trace]{"spending": spending}

func TestParameter(t *testing.T) { register(t, spending) }

func register(t *testing.T, p goracle.Property[history, goracle.Trace]) { goracle.Run(t, p) }

func TestFactory(t *testing.T) { goracle.Run(t, makeSpending()) }

func makeSpending() goracle.Property[history, goracle.Trace] { return spending }

// Setup and cleanup may surround a registration, and a fatal may stop a
// test whose setup failed before it.
func TestSetup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	t.Cleanup(func() { <-ctx.Done() })
	t.Setenv("TZ", "UTC")
	logger := zaptest.NewLogger(t)
	logger.Info("started")
	path := fixture(t)
	if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	goracle.Run(t, spending)
}

func fixture(t *testing.T) string {
	path := filepath.Join(t.TempDir(), "seed")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// The guard that Fuzz needs under a project prefix.
func FuzzConfigured(f *testing.F) {
	run, err := quotaConfig.Read()
	if err != nil {
		f.Fatal(err)
	}
	if skip, _ := run.SkipsReplay(); skip {
		f.Skip()
	}
	spending.Fuzz(f)
}

// TestMain hands m to a helper, which hands it to goleak.
func TestMain(m *testing.M) { verify(m) }

func verify(m *testing.M) { goleak.VerifyTestMain(m) }
