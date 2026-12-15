package backend

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func seedWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSeedBundledDataCopiesWhenMissing(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	seedWrite(t, filepath.Join(src, "apps", "builtin", "demo", "app.yaml"), "name: demo\n")
	seedWrite(t, filepath.Join(src, "plugins", "drydocks", "linux", "amd64", "demo.hdp"), "binary")
	seedWrite(t, filepath.Join(src, "plugins", "barrelmen", "linux", "amd64", "telegram.md"), "# Telegram Barrelman\n")

	t.Chdir(src)
	cfg := config.Config{DataDir: dst}
	cfg.Normalize()
	seedBundledData(cfg)

	got, err := os.ReadFile(filepath.Join(dst, "apps", "builtin", "demo", "app.yaml"))
	if err != nil {
		t.Fatalf("seeded catalog: %v", err)
	}
	if string(got) != "name: demo\n" {
		t.Errorf("seeded app.yaml = %q", got)
	}
	so, err := os.ReadFile(filepath.Join(dst, "plugins", "drydocks", "linux", "amd64", "demo.hdp"))
	if err != nil || string(so) != "binary" {
		t.Errorf("seeded plugin = %q, %v", so, err)
	}
	md, err := os.ReadFile(filepath.Join(dst, "plugins", "barrelmen", "linux", "amd64", "telegram.md"))
	if err != nil || string(md) != "# Telegram Barrelman\n" {
		t.Errorf("seeded barrelman readme = %q, %v", md, err)
	}
}

func TestSeedBundledDataNoopWhenPresent(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	seedWrite(t, filepath.Join(src, "apps", "builtin", "demo", "app.yaml"), "name: from-image\n")
	seedWrite(t, filepath.Join(dst, "apps", "builtin", "keep.txt"), "operator-file")

	t.Chdir(src)
	cfg := config.Config{DataDir: dst}
	cfg.Normalize()
	seedBundledData(cfg)

	// Existing builtin tree is operator state: left untouched.
	if _, err := os.Stat(filepath.Join(dst, "apps", "builtin", "demo", "app.yaml")); !os.IsNotExist(err) {
		t.Errorf("seed must not overwrite existing builtin tree (stat err = %v)", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dst, "apps", "builtin", "keep.txt")); string(got) != "operator-file" {
		t.Errorf("keep.txt = %q", got)
	}
}

func TestSeedBundledDataSameDirNoop(t *testing.T) {
	src := t.TempDir()
	seedWrite(t, filepath.Join(src, "apps", "builtin", "demo", "app.yaml"), "name: demo\n")
	t.Chdir(src)
	cfg := config.Config{DataDir: "."}
	cfg.Normalize()
	seedBundledData(cfg) // must not error or duplicate-copy onto itself
	if got, _ := os.ReadFile(filepath.Join(src, "apps", "builtin", "demo", "app.yaml")); string(got) != "name: demo\n" {
		t.Errorf("app.yaml = %q", got)
	}
}
