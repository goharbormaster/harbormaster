package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestHandlerDefaultsAndClustersEndpoints(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "clusters.json")
	srv, err := NewServer(config.Config{StoreDSN: storePath, DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	handler := srv.Handler()

	// /api/defaults must return a populated default config.
	req := httptest.NewRequest(http.MethodGet, "/api/defaults", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/defaults: status %d body %s", rec.Code, rec.Body.String())
	}
	var defaults api.DeployRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &defaults); err != nil {
		t.Fatalf("decode defaults: %v", err)
	}
	if defaults.Cluster.ControlPlane.Count != 1 {
		t.Errorf("default controlPlane count = %d, want 1", defaults.Cluster.ControlPlane.Count)
	}
	if defaults.Cluster.Provision.PodCIDR != model.DefaultPodCIDR {
		t.Errorf("default PodCIDR = %q, want %q", defaults.Cluster.Provision.PodCIDR, model.DefaultPodCIDR)
	}
	if defaults.Cluster.ControlPlane.Role != model.NodeRoleControlPlane {
		t.Errorf("default controlPlane role = %q", defaults.Cluster.ControlPlane.Role)
	}

	// /api/clusters on an empty store returns an empty JSON array.
	req = httptest.NewRequest(http.MethodGet, "/api/clusters", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/clusters: status %d", rec.Code)
	}
	var clusters []model.ClusterRecord
	if err := json.Unmarshal(rec.Body.Bytes(), &clusters); err != nil {
		t.Fatalf("decode clusters: %v", err)
	}
	if len(clusters) != 0 {
		t.Errorf("want 0 clusters, got %d", len(clusters))
	}

	// /api/status?cluster=x for an unknown cluster is idle, not an error.
	req = httptest.NewRequest(http.MethodGet, "/api/status?cluster=nope", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status: status %d", rec.Code)
	}
	var st api.JobStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if st.State != "idle" {
		t.Errorf("status state = %q, want idle", st.State)
	}
}

// Date filtering on GET /api/jobs: date-only bounds select whole UTC
// days ([from, to) half-open), RFC3339 bounds pass through, and
// malformed/reversed ranges are 400s.
func TestHandleListJobsDateFilter(t *testing.T) {
	srv, err := NewServer(config.Config{StoreDSN: filepath.Join(t.TempDir(), "clusters.json"), DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	handler := srv.Handler()
	ctx := context.Background()

	seed := []model.JobRecord{
		{ID: "job-1", Cluster: "demo", User: "alice", Action: "deploy", State: "completed", StartedAt: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)},
		{ID: "job-2", Cluster: "demo", User: "alice", Action: "deploy", State: "completed", StartedAt: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)},
		{ID: "job-3", Cluster: "demo", User: "bob", Action: "deploy", State: "failed", StartedAt: time.Date(2026, 12, 11, 23, 30, 0, 0, time.UTC)},
	}
	for _, r := range seed {
		if err := srv.jobStore.Upsert(ctx, r); err != nil {
			t.Fatal(err)
		}
	}

	getJobs := func(path string) (int, int) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			return rec.Code, -1
		}
		var resp struct {
			Total int `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode jobs response: %v", err)
		}
		return rec.Code, resp.Total
	}

	// Whole UTC day 2026-12-11 (date-only from==to expands to that day).
	if code, total := getJobs("/api/jobs?from=2026-12-11&to=2026-12-11"); code != 200 || total != 2 {
		t.Errorf("same-day range: code=%d total=%d, want 200/2", code, total)
	}
	// RFC3339 window covering only job-2.
	if code, total := getJobs("/api/jobs?from=2026-12-11T00:00:00Z&to=2026-12-11T12:00:00Z"); code != 200 || total != 1 {
		t.Errorf("rfc3339 window: code=%d total=%d, want 200/1", code, total)
	}
	// Malformed and reversed ranges are rejected.
	if code, _ := getJobs("/api/jobs?from=banana"); code != http.StatusBadRequest {
		t.Errorf("malformed from: code=%d, want 400", code)
	}
	if code, _ := getJobs("/api/jobs?from=2026-12-12&to=2026-12-11"); code != http.StatusBadRequest {
		t.Errorf("reversed range: code=%d, want 400", code)
	}
}
