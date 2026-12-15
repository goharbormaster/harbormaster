package handlers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func kubeconfigPathTestServer(dir string) *Server {
	cfg := config.Config{DataDir: dir}
	cfg.Normalize()
	return &Server{cfg: cfg}
}

func TestKubeconfigWritePath(t *testing.T) {
	s := kubeconfigPathTestServer(t.TempDir())
	cases := map[string]string{
		"":                    "",
		"incluster":           "incluster",
		"foo.yaml":            filepath.Join(s.cfg.KubeconfigsDir, "foo.yaml"),
		"sub/foo.yaml":        filepath.Join(s.cfg.KubeconfigsDir, "foo.yaml"),
		"/abs/foo.yaml":       filepath.Join(s.cfg.KubeconfigsDir, "foo.yaml"),
		"/data/settings.json": filepath.Join(s.cfg.KubeconfigsDir, "settings.json"),
		`C:\win\foo.yaml`:     filepath.Join(s.cfg.KubeconfigsDir, filepath.Base(`C:\win\foo.yaml`)),
		"  spaced.yaml  ":     filepath.Join(s.cfg.KubeconfigsDir, "spaced.yaml"),
	}
	for in, want := range cases {
		if got := s.kubeconfigWritePath(in); got != want {
			t.Errorf("kubeconfigWritePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestKubeconfigReadPathLegacyFallback(t *testing.T) {
	root := t.TempDir()
	s := kubeconfigPathTestServer(root)
	kubeDir := s.cfg.KubeconfigsDir
	if err := os.MkdirAll(kubeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Neither exists: bare name returned as-is (caller errors on read).
	if got := s.kubeconfigReadPath("missing.yaml"); got != "missing.yaml" {
		t.Errorf("missing bare = %q, want bare", got)
	}
	// Legacy CWD-relative file only: returned as-is.
	legacy := filepath.Join(root, "legacy.yaml")
	if err := os.WriteFile(legacy, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	if got := s.kubeconfigReadPath("legacy.yaml"); got != "legacy.yaml" {
		t.Errorf("legacy-only = %q, want bare legacy path", got)
	}
	// Kubeconfigs-dir file takes precedence once present.
	if err := os.WriteFile(filepath.Join(kubeDir, "legacy.yaml"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(kubeDir, "legacy.yaml")
	if got := s.kubeconfigReadPath("legacy.yaml"); got != want {
		t.Errorf("both present = %q, want kubeconfigs-dir path %q", got, want)
	}
	// Paths with directories pass through untouched.
	if got := s.kubeconfigReadPath("sub/x.yaml"); got != "sub/x.yaml" {
		t.Errorf("dir path = %q, want untouched", got)
	}
}
