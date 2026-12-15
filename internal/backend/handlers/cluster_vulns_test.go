package handlers

import (
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/apps"
)

func TestVulnAutoScanDue(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	fresh := apps.VulnScanResult{Scanned: true, ScannedAt: now.Add(-10 * time.Minute).Format(time.RFC3339)}
	stale := apps.VulnScanResult{Scanned: true, ScannedAt: now.Add(-2 * time.Hour).Format(time.RFC3339)}

	if vulnAutoScanDue(0, apps.VulnScanResult{}, now) {
		t.Error("interval 0 must never be due")
	}
	if !vulnAutoScanDue(30, apps.VulnScanResult{}, now) {
		t.Error("never scanned must be due")
	}
	if vulnAutoScanDue(60, fresh, now) {
		t.Error("10-minute-old scan must not be due at 60m interval")
	}
	if !vulnAutoScanDue(30, stale, now) {
		t.Error("2-hour-old scan must be due at 30m interval")
	}
	if !vulnAutoScanDue(1440, apps.VulnScanResult{Scanned: true, ScannedAt: "garbage"}, now) {
		t.Error("unparseable timestamp must be due")
	}
	if vulnAutoScanDue(1440, stale, now) {
		t.Error("2-hour-old scan must not be due at 24h interval")
	}
}

func TestAllowedVulnScanIntervals(t *testing.T) {
	for _, ok := range []int{0, 30, 60, 360, 1440} {
		if !allowedVulnScanIntervals[ok] {
			t.Errorf("interval %d must be allowed", ok)
		}
	}
	for _, bad := range []int{-1, 1, 15, 120, 9999} {
		if allowedVulnScanIntervals[bad] {
			t.Errorf("interval %d must be rejected", bad)
		}
	}
}
