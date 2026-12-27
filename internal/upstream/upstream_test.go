package upstream

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUnchanged(t *testing.T) {
	for name, change := range map[string]func(dir string) error{
		"nothing": func(string) error { return nil },
		"edited":  func(dir string) error { return os.WriteFile(filepath.Join(dir, "a.md"), []byte("new"), 0o644) },
		"added":   func(dir string) error { return os.WriteFile(filepath.Join(dir, "b.md"), nil, 0o644) },
		"removed": func(dir string) error { return os.Remove(filepath.Join(dir, "a.md")) },
		"no git":  func(dir string) error { return os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, "git")) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{
				{"init", "--quiet"},
				{"add", "a.md"},
				{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "one"},
			} {
				if _, err := git(t.Context(), dir, args...); err != nil {
					t.Fatal(err)
				}
			}
			if err := change(dir); err != nil {
				t.Fatal(err)
			}
			if err := unchanged(t.Context(), dir); errors.Is(err, errChanged) != (name != "nothing") {
				t.Errorf("unchanged gave %v", err)
			}
		})
	}
}
