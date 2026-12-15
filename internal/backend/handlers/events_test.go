package handlers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/barrelmen"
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
