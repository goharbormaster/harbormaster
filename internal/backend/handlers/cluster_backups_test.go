package handlers

import (
	"strings"
	"testing"
	"time"
)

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
