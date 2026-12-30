package handlers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/k8s"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func waitForLogLines(t *testing.T, path, substr string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(path)
		if strings.Count(string(data), substr) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s contains %q %d time(s), want >= %d:\n%s", path, substr, strings.Count(string(data), substr), want, data)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDispatchEventReachesLogSink(t *testing.T) {
	dataDir := t.TempDir()
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, _ := scopedServer(rec)
	s.barrelmen = barrelmen.NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(s.barrelmen.Close)
	s.barrelmen.SetConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)

	s.dispatchEvent("cluster.deleted", "warning", "Cluster deleted", "", "delete", &rec, nil)
	logPath := filepath.Join(dataDir, "alerts.log")
	waitForLogLines(t, logPath, `"event":"cluster.deleted"`, 1)
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"domain":"prod"`) || !strings.Contains(string(data), `"clusterName":"edge-1"`) {
		t.Fatalf("alert not enriched with cluster/domain: %s", data)
	}
}

func TestNoteClusterHealthTransitionsOnly(t *testing.T) {
	dataDir := t.TempDir()
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, _ := scopedServer(rec)
	s.barrelmen = barrelmen.NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(s.barrelmen.Close)
	s.barrelmen.SetConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	logPath := filepath.Join(dataDir, "alerts.log")

	s.noteClusterHealth(rec, true)
	waitForLogLines(t, logPath, `"event":"cluster.degraded"`, 1)
	// Repeat reports while still degraded must not re-alert.
	s.noteClusterHealth(rec, true)
	time.Sleep(150 * time.Millisecond)
	data, _ := os.ReadFile(logPath)
	if got := strings.Count(string(data), `"event":"cluster.degraded"`); got != 1 {
		t.Fatalf("cluster.degraded dispatched %d times, want 1:\n%s", got, data)
	}

	s.noteClusterHealth(rec, false)
	waitForLogLines(t, logPath, `"event":"cluster.recovered"`, 1)

	// Forgetting a deleted cluster resets its transition state.
	s.noteClusterHealth(rec, true)
	s.forgetClusterHealth(rec.ID)
	s.noteClusterHealth(rec, true)
	waitForLogLines(t, logPath, `"event":"cluster.degraded"`, 3)
}

func TestNoteClusterReachabilityTransitionsOnly(t *testing.T) {
	dataDir := t.TempDir()
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, _ := scopedServer(rec)
	s.barrelmen = barrelmen.NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(s.barrelmen.Close)
	s.barrelmen.SetConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	logPath := filepath.Join(dataDir, "alerts.log")

	s.noteClusterReachability(rec, false)
	waitForLogLines(t, logPath, `"event":"cluster.unreachable"`, 1)
	// Repeat reports while still unreachable must not re-alert.
	s.noteClusterReachability(rec, false)
	time.Sleep(150 * time.Millisecond)
	data, _ := os.ReadFile(logPath)
	if got := strings.Count(string(data), `"event":"cluster.unreachable"`); got != 1 {
		t.Fatalf("cluster.unreachable dispatched %d times, want 1:\n%s", got, data)
	}

	s.noteClusterReachability(rec, true)
	waitForLogLines(t, logPath, `"event":"cluster.reachable"`, 1)

	// Forgetting a deleted cluster resets its transition state.
	s.noteClusterReachability(rec, false)
	s.forgetClusterHealth(rec.ID)
	s.noteClusterReachability(rec, false)
	waitForLogLines(t, logPath, `"event":"cluster.unreachable"`, 3)
}

func TestNoteScaleFailureDedupsUntilSuccess(t *testing.T) {
	dataDir := t.TempDir()
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, _ := scopedServer(rec)
	s.barrelmen = barrelmen.NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(s.barrelmen.Close)
	s.barrelmen.SetConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	logPath := filepath.Join(dataDir, "alerts.log")

	s.noteScaleFailure(rec, "up", "edge-1-worker-1", "placeholder", "boom")
	waitForLogLines(t, logPath, `"event":"autoscaler.scale-failed"`, 1)
	// Same failure again: no repeat.
	s.noteScaleFailure(rec, "up", "edge-1-worker-1", "placeholder", "boom")
	time.Sleep(150 * time.Millisecond)
	data, _ := os.ReadFile(logPath)
	if got := strings.Count(string(data), `"event":"autoscaler.scale-failed"`); got != 1 {
		t.Fatalf("autoscaler.scale-failed dispatched %d times, want 1:\n%s", got, data)
	}
	// A different failure alerts.
	s.noteScaleFailure(rec, "down", "edge-1-worker-1", "refused", "nope")
	waitForLogLines(t, logPath, `"event":"autoscaler.scale-failed"`, 2)
	// A success clears the streak: the same key alerts again.
	s.noteScaleSuccess(rec)
	s.noteScaleFailure(rec, "up", "edge-1-worker-1", "placeholder", "boom")
	waitForLogLines(t, logPath, `"event":"autoscaler.scale-failed"`, 3)
}

func TestNoteGPUHealthTransitionsOnly(t *testing.T) {
	dataDir := t.TempDir()
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, _ := scopedServer(rec)
	s.barrelmen = barrelmen.NewManager(filepath.Join(dataDir, "plugins", "barrelmen"), dataDir)
	t.Cleanup(s.barrelmen.Close)
	s.barrelmen.SetConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "all", Targets: []string{"log"}}}, 0)
	logPath := filepath.Join(dataDir, "alerts.log")

	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{XIDErrorCode: 79})
	waitForLogLines(t, logPath, `"event":"gpu.health-degraded"`, 1)
	// Same XID again: no repeat.
	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{XIDErrorCode: 79})
	time.Sleep(150 * time.Millisecond)
	data, _ := os.ReadFile(logPath)
	if got := strings.Count(string(data), `"event":"gpu.health-degraded"`); got != 1 {
		t.Fatalf("gpu.health-degraded dispatched %d times, want 1:\n%s", got, data)
	}
	// A missing exporter snapshot is not a recovery.
	s.noteGPUHealth(rec, nil)
	// Clearing the XID recovers.
	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{XIDErrorCode: 0})
	waitForLogLines(t, logPath, `"event":"gpu.health-recovered"`, 1)
	// A non-NVIDIA health issue degrades, and clearing it recovers.
	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{HealthIssue: "intel:gpu=critical"})
	waitForLogLines(t, logPath, `"event":"gpu.health-degraded"`, 2)
	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{HealthIssue: "intel:gpu=critical"})
	time.Sleep(150 * time.Millisecond)
	data, _ = os.ReadFile(logPath)
	if got := strings.Count(string(data), `"event":"gpu.health-degraded"`); got != 2 {
		t.Fatalf("gpu.health-degraded dispatched %d times, want 2:\n%s", got, data)
	}
	s.noteGPUHealth(rec, &k8s.GPUDeviceMetrics{})
	waitForLogLines(t, logPath, `"event":"gpu.health-recovered"`, 2)
}

func TestJobStallMarkObserve(t *testing.T) {
	now := time.Now()
	var m jobStallMark
	if m.observe(10, now, time.Minute) {
		t.Fatal("first observation must not alert")
	}
	if m.observe(10, now.Add(30*time.Second), time.Minute) {
		t.Fatal("before the threshold must not alert")
	}
	if !m.observe(10, now.Add(time.Minute), time.Minute) {
		t.Fatal("same progress past the threshold must alert")
	}
	if m.observe(10, now.Add(2*time.Minute), time.Minute) {
		t.Fatal("one alert per stall")
	}
	if m.observe(20, now.Add(3*time.Minute), time.Minute) {
		t.Fatal("progress change re-arms without alerting")
	}
	if !m.observe(20, now.Add(5*time.Minute), time.Minute) {
		t.Fatal("next stall must alert again")
	}
}
