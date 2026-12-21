package pluto

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetName(t *testing.T) {
	got, err := assetName("v5.24.7", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if got != "pluto_5.24.7_linux_amd64.tar.gz" {
		t.Errorf("assetName = %q", got)
	}
	got, err = assetName("5.24.7", "windows", "arm64")
	if err != nil || got != "pluto_5.24.7_windows_arm64.tar.gz" {
		t.Errorf("windows arm64 = %q, %v", got, err)
	}
	if _, err := assetName("v1.0.0", "plan9", "amd64"); err == nil {
		t.Error("unsupported OS must error")
	}
}

func TestNormalizeTargetVersion(t *testing.T) {
	cases := map[string]string{
		"1.36":    "v1.36.0",
		"v1.36":   "v1.36.0",
		"v1.36.2": "v1.36.2",
		"1.35.9":  "v1.35.9",
	}
	for in, want := range cases {
		got, err := NormalizeTargetVersion(in)
		if err != nil || got != want {
			t.Errorf("NormalizeTargetVersion(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "v1.x", "1.36-beta", "1.2.3.4"} {
		if _, err := NormalizeTargetVersion(bad); err == nil {
			t.Errorf("NormalizeTargetVersion(%q) must error", bad)
		}
	}
}

func TestParseScanOutput(t *testing.T) {
	sample := []byte(`{
  "items": [
    {
      "name": "cert-manager/cert-manager-webhook",
      "namespace": "cert-manager",
      "api": {
        "version": "admissionregistration.k8s.io/v1beta1",
        "kind": "MutatingWebhookConfiguration",
        "deprecated-in": "v1.16.0",
        "removed-in": "v1.19.0",
        "replacement-api": "admissionregistration.k8s.io/v1",
        "component": "k8s"
      },
      "deprecated": true,
      "removed": false
    }
  ],
  "target-versions": {"k8s": "v1.36.0"}
}`)
	items, err := parseScanOutput(sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	it := items[0]
	if it.Name != "cert-manager/cert-manager-webhook" || it.Namespace != "cert-manager" ||
		it.API.Version != "admissionregistration.k8s.io/v1beta1" ||
		it.API.ReplacementAPI != "admissionregistration.k8s.io/v1" ||
		it.API.RemovedIn != "v1.19.0" || !it.Deprecated || it.Removed {
		t.Errorf("parsed item = %+v", it)
	}

	empty, err := parseScanOutput([]byte(""))
	if err != nil || len(empty) != 0 {
		t.Errorf("empty output = %v, %v; want no findings", empty, err)
	}
	if _, err := parseScanOutput([]byte("not json")); err == nil {
		t.Error("invalid JSON must error")
	}
}

func TestLookupExplicitPath(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "mypluto")
	if err := os.WriteFile(binPath, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, ok := Lookup(Options{CacheDir: dir, ExplicitPath: binPath})
	if !ok || r.Path != binPath || r.Source != "explicit" {
		t.Errorf("Lookup explicit = %+v, %v; want explicit hit", r, ok)
	}

	// Explicit but missing: Lookup misses, Ensure errors (never
	// silently falls back to a downloaded copy).
	missing := filepath.Join(dir, "missing")
	if _, ok := Lookup(Options{CacheDir: dir, ExplicitPath: missing}); ok {
		t.Error("Lookup must miss for a missing explicit binary")
	}
	if _, err := Ensure(context.Background(), Options{CacheDir: dir, ExplicitPath: missing, AllowDownload: true}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("Ensure err = %v, want does-not-exist error", err)
	}
}

func TestEnsureDownloadNotAllowed(t *testing.T) {
	// PATH lookup happens before the download check; on a host
	// without pluto installed Ensure must refuse to download when
	// AllowDownload is false. Guard: only assert when pluto is
	// genuinely absent from PATH and cache.
	if _, ok := Lookup(Options{CacheDir: t.TempDir()}); ok {
		t.Skip("pluto installed on this host; cannot test download-disabled path")
	}
	if _, err := Ensure(context.Background(), Options{CacheDir: t.TempDir(), AllowDownload: false}); err == nil {
		t.Fatal("Ensure with downloads disallowed must error when no binary exists")
	} else if !strings.Contains(err.Error(), "install Pluto") {
		t.Errorf("err = %v, want install hint", err)
	}
}

func TestDownloadProgressTracking(t *testing.T) {
	beginDownloadProgress()
	defer endDownloadProgress()
	downloadTotal.Store(10)
	w := progressWriter{w: io.Discard}
	if _, err := w.Write(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	if p := DownloadProgress(); !p.Active || p.Downloaded != 4 || p.Total != 10 {
		t.Errorf("progress = %+v, want active 4/10", p)
	}
}
