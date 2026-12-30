package handlers

import (
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/k8s"
)

func TestVeleroReady(t *testing.T) {
	if veleroReady(nil) {
		t.Error("no backup storage location must mean not ready")
	}
	if !veleroReady([]k8s.VeleroBackupLocation{{Name: "default", Phase: "Unavailable"}}) {
		t.Error("an unhealthy location is still shown so it can be fixed")
	}
}

func TestBackupDue(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	if backupDue(0, time.Time{}, now) {
		t.Error("interval 0 must never be due")
	}
	if !backupDue(60, time.Time{}, now) {
		t.Error("never-run schedule must be due")
	}
	if backupDue(60, now.Add(-59*time.Minute), now) {
		t.Error("59m after the last run is not due for a 60m interval")
	}
	if !backupDue(60, now.Add(-60*time.Minute), now) {
		t.Error("60m after the last run is due")
	}
}

func TestRestoreCRName(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 34, 56, 0, time.UTC)
	if got, want := restoreCRName("hm-demo-20261230-120000", now), "hm-restore-hm-demo-20261230-120000-20261230-123456"; got != want {
		t.Errorf("restoreCRName = %q, want %q", got, want)
	}
	if got, want := restoreCRName("!!!", now), "hm-restore-backup-20261230-123456"; got != want {
		t.Errorf("restoreCRName fallback = %q, want %q", got, want)
	}
}

func TestBackupCRName(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 34, 56, 0, time.UTC)
	cases := []struct {
		cluster string
		want    string
	}{
		{"demo", "hm-demo-20261230-123456"},
		{"Demo Cluster!", "hm-demo-cluster-20261230-123456"},
		{"  --edge-- ", "hm-edge-20261230-123456"},
		{"名前", "hm-cluster-20261230-123456"},
		{strings.Repeat("a", 60), "hm-" + strings.Repeat("a", 40) + "-20261230-123456"},
	}
	for _, tc := range cases {
		if got := backupCRName(tc.cluster, now); got != tc.want {
			t.Errorf("backupCRName(%q) = %q, want %q", tc.cluster, got, tc.want)
		}
	}
}
