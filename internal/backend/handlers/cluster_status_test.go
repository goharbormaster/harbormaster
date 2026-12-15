package handlers

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestEffectiveClusterStatus(t *testing.T) {
	cases := []struct {
		stored   model.ClusterStatus
		allReady bool
		checkOk  bool
		want     string
	}{
		{model.ClusterStatusReady, true, true, "ready"},
		{model.ClusterStatusReady, false, true, "degraded"},
		{model.ClusterStatusRunning, false, true, "degraded"},
		{model.ClusterStatusDegraded, true, true, "ready"},
		{model.ClusterStatusDegraded, false, true, "degraded"},
		{model.ClusterStatusReady, false, false, "ready"},          // check failed: keep stored
		{model.ClusterStatusDegraded, true, false, "degraded"},     // check failed: keep stored
		{model.ClusterStatusRegistered, false, true, "registered"}, // untouched statuses pass through
		{model.ClusterStatusProvisioning, false, true, "provisioning"},
		{model.ClusterStatusStopped, false, true, "stopped"},
	}
	for _, c := range cases {
		if got := effectiveClusterStatus(c.stored, c.allReady, c.checkOk); got != c.want {
			t.Errorf("effectiveClusterStatus(%s, ready=%v, ok=%v) = %q, want %q", c.stored, c.allReady, c.checkOk, got, c.want)
		}
	}
}
