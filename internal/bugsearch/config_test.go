package bugsearch

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The default bench is the shipped one, whatever the working directory.
func TestDefaultBenchIsTheModulesOwn(t *testing.T) {
	t.Chdir(t.TempDir())
	bench, err := BenchDir(t.Context(), "")
	if err != nil || !exists(filepath.Join(bench, "p-map", "manifest.json")) {
		t.Fatalf("bench %q %v", bench, err)
	}
}

// serveModule writes path@version with files into a GOPROXY folder.
func serveModule(t *testing.T, proxy, path, version string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(proxy, filepath.FromSlash(path), "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, text := range files {
		w, err := z.Create(path + "@" + version + "/" + name)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{".info": `{"Version":"` + version + `"}`, ".mod": files["go.mod"]} {
		if err := os.WriteFile(filepath.Join(dir, version+name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A binary whose source folder is gone, or was never recorded (-trimpath),
// finds its release in the module cache and downloads it when missing.
func TestLocateModuleFallsBackToTheModuleCache(t *testing.T) {
	proxy := t.TempDir()
	serveModule(t, proxy, "example.com/fw", "v1.0.0", map[string]string{
		"go.mod":                  "module example.com/fw\n\ngo 1.26\n",
		"bench/lib/manifest.json": "{}\n",
	})
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())
	for _, source := range []string{filepath.Join(t.TempDir(), "gone"), "example.com/fw"} {
		dir, err := locateModule(t.Context(), source, "example.com/fw", "v1.0.0")
		if err != nil || !exists(filepath.Join(dir, "bench", "lib", "manifest.json")) {
			t.Fatalf("from %s: %q %v", source, dir, err)
		}
	}
	if _, err := locateModule(t.Context(), "example.com/fw", "example.com/fw", "(devel)"); err == nil || !strings.Contains(err.Error(), "set BUG_SEARCH_FRAMEWORK and pass --bench") {
		t.Fatalf("a development build without its source: %v", err)
	}
}

// A source folder holds the module when its go.mod names it, as the go
// command reads the module line, a comment included.
func TestLocateModuleReadsTheModuleLineAsGoDoes(t *testing.T) {
	source := t.TempDir()
	writeFiles(t, source, map[string]string{"go.mod": "module example.com/fw // the framework\n"})
	if dir, err := locateModule(t.Context(), source, "example.com/fw", "(devel)"); err != nil || dir != source {
		t.Fatalf("got %q %v, want the source folder", dir, err)
	}
}
