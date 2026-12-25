package apps

import (
	"path/filepath"
	"testing"
)

func TestVulnScanPersistsAcrossManagers(t *testing.T) {
	appsDir := filepath.Join(t.TempDir(), "apps")
	m1 := NewManager(appsDir)
	m1.storeVulnScan("cluster-a", &VulnScanResult{
		Scanned:   true,
		ScannedAt: "2026-01-01T00:00:00Z",
		Items:     []VulnImageResult{{Image: "example/app:1", Error: "boom"}},
	})
	m1.storeVulnScan("cluster-b", &VulnScanResult{Scanned: true})

	m2 := NewManager(appsDir)
	got := m2.LastVulnScan("cluster-a")
	if !got.Scanned || got.ScannedAt != "2026-01-01T00:00:00Z" || len(got.Items) != 1 || got.Items[0].Image != "example/app:1" {
		t.Fatalf("reloaded result = %+v", got)
	}
	if !m2.LastVulnScan("cluster-b").Scanned {
		t.Error("cluster-b result lost")
	}

	// Forgetting one cluster must not wipe the others on disk.
	m2.ForgetClusterVulnResult("cluster-a")
	m3 := NewManager(appsDir)
	if m3.LastVulnScan("cluster-a").Scanned {
		t.Error("forgotten result came back after restart")
	}
	if !m3.LastVulnScan("cluster-b").Scanned {
		t.Error("cluster-b result lost after forgetting cluster-a")
	}
}
