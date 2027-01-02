package backend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

// job.started alerts dispatch once per job even though the record
// hook fires again mid-job (e.g. SetAppInfo), and the terminal
// event follows normally.
func TestRecordJobDispatchesStartedOnce(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewServer(config.Config{StoreDSN: filepath.Join(dataDir, "clusters.json"), DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.h.SetBarrelmenConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{
			{Name: "started", Events: []string{"job.started"}, Targets: []string{"log"}},
			{Name: "done", Events: []string{"job.completed"}, Targets: []string{"log"}},
		}, 0)

	rec := model.JobRecord{ID: "job-1", Cluster: "demo", ClusterID: "c1", Action: "deploy", State: "running", StartedAt: time.Now()}
	srv.recordJob(rec)
	srv.recordJob(rec) // duplicate mid-job record: must not re-alert
	done := rec
	done.State = "completed"
	srv.recordJob(done)

	logPath := filepath.Join(dataDir, "alerts.log")
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(logPath)
		if err == nil && strings.Count(string(data), `"job.started"`) == 1 && strings.Count(string(data), `"job.completed"`) == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("alerts.log = %q (err %v), want one job.started + one job.completed", data, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRecordJobDispatchesVeleroEvents(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewServer(config.Config{StoreDSN: filepath.Join(dataDir, "clusters.json"), DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.h.SetBarrelmenConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{
			{Name: "backup-failed", Events: []string{"backup.failed"}, Targets: []string{"log"}},
			{Name: "restore-done", Events: []string{"restore.completed"}, Targets: []string{"log"}},
		}, 0)

	srv.recordJob(model.JobRecord{
		ID: "job-backup", Cluster: "demo", ClusterID: "c1", Action: "backup",
		State: "failed", Error: "Velero backup Failed: boom", StartedAt: time.Now(),
	})
	srv.recordJob(model.JobRecord{
		ID: "job-restore", Cluster: "demo", ClusterID: "c1", Action: "restore",
		State: "completed", StartedAt: time.Now(),
	})

	logPath := filepath.Join(dataDir, "alerts.log")
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(logPath)
		log := string(data)
		if err == nil && strings.Contains(log, `"event":"backup.failed"`) &&
			strings.Contains(log, `"event":"restore.completed"`) &&
			strings.Contains(log, "Velero backup Failed: boom") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("alerts.log = %q (err %v), want backup.failed + restore.completed", log, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestDispatchLoginFailedAlert(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewServer(config.Config{StoreDSN: filepath.Join(dataDir, "clusters.json"), DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.h.SetBarrelmenConfig(true,
		map[string]map[string]string{"log": {"path": "alerts.log"}},
		[]model.BarrelmanRule{{Name: "auth", Events: []string{"auth.login-failed"}, Targets: []string{"log"}}}, 0)

	srv.dispatchLoginFailed("alice", "invalid credentials")

	logPath := filepath.Join(dataDir, "alerts.log")
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(logPath)
		if err == nil && strings.Contains(string(data), `"event":"auth.login-failed"`) && strings.Contains(string(data), `"username":"alice"`) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("alerts.log = %q (err %v), want auth.login-failed for alice", data, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
