package bugsearch

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPnpmTimeoutNeedsFreshMarker(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "node_modules"), 0700); err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(dir, "pnpm")
	for _, fresh := range []bool{true, false} {
		body := "#!/bin/sh\n"
		if fresh {
			body += "echo installed > node_modules/.modules.yaml\n"
		}
		body += "exec sleep 5\n"
		if err := os.WriteFile(tool, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		result, err := runSetupCommand(t.Context(), "pnpm install", dir, 0.3, append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH")))
		if err != nil {
			t.Fatal(err)
		}
		if result.PnpmHang != fresh || result.failed() == fresh {
			t.Fatalf("fresh=%v: %+v", fresh, result)
		}
	}
}
