package process

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestLock(t *testing.T) {
	if !Supported {
		t.Skip(ErrUnsupported)
	}
	name := filepath.Join(t.TempDir(), "lock")
	if _, err := Locked(name); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	held, err := Lock(name)
	if err != nil || held == nil {
		t.Fatalf("Lock: %v, %v", held, err)
	}
	if again, err := Lock(name); again != nil || err != nil {
		t.Errorf("a held file is locked again: %v, %v", again, err)
	}
	if locked, err := Locked(name); !locked || err != nil {
		t.Errorf("a held file: locked %t, %v", locked, err)
	}
	held.Close()
	if locked, err := Locked(name); locked || err != nil {
		t.Errorf("a released file: locked %t, %v", locked, err)
	}
}
