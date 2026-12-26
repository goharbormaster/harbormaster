package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeBundleSource(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "bundles.yaml")
	content := `bundles:
  - id: base
    name: Base
    description: base apps
    apps:
      - id: metrics-server
        order: 1
      - id: ingress-nginx
        order: 2
  - id: gitops
    name: GitOps
    extends:
      - base
    apps:
      - id: argocd
        order: 1
    readme: |
      # GitOps

      Includes Argo CD.
`
	if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestWriteAndCheckBundles(t *testing.T) {
	dir := t.TempDir()
	src := writeBundleSource(t, dir)
	out := filepath.Join(dir, "bundles", "builtin")

	def, err := loadBundles(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(def.Bundles) != 2 {
		t.Fatalf("bundles = %d, want 2", len(def.Bundles))
	}
	for _, b := range def.Bundles {
		if err := writeBundle(b, out); err != nil {
			t.Fatal(err)
		}
	}
	// Generated files exist (README only for bundles that declare one).
	for _, id := range []string{"base", "gitops"} {
		if _, err := os.Stat(filepath.Join(out, id, "bundle.yaml")); err != nil {
			t.Fatalf("%s bundle.yaml: %v", id, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "gitops", "README.md")); err != nil {
		t.Fatalf("gitops README.md: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "base", "README.md")); !os.IsNotExist(err) {
		t.Fatalf("base README.md should not exist: %v", err)
	}
	// The raw definition keeps the extends (resolved by the server).
	raw, _ := os.ReadFile(filepath.Join(out, "gitops", "bundle.yaml"))
	if string(raw) == "" || !contains(string(raw), "extends:") {
		t.Fatalf("gitops bundle.yaml lost extends: %s", raw)
	}
	// In sync after generation.
	if err := checkBundles(def, out); err != nil {
		t.Fatalf("check after generate = %v", err)
	}
	// Content drift is detected.
	target := filepath.Join(out, "base", "bundle.yaml")
	if err := os.WriteFile(target, []byte("id: base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkBundles(def, out); err == nil {
		t.Error("content drift must be detected")
	}
	// Restore, then a stale directory is detected too.
	if err := writeBundle(def.Bundles[0], out); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(out, "stale")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "bundle.yaml"), []byte("id: stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkBundles(def, out); err == nil {
		t.Error("stale bundle directory must be detected")
	}
}

func TestLoadBundlesMissingFile(t *testing.T) {
	if _, err := loadBundles(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("missing source must fail")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
