package backend

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestExportJobsJSONAndCSV(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	now := time.Now().UTC()
	seedJob(t, srv, model.JobRecord{ID: "job-a", Cluster: "alpha", User: "root", Subject: "local:root", Provider: "local", Action: "deploy", State: "completed", StartedAt: now.Add(-time.Hour)})
	seedJob(t, srv, model.JobRecord{ID: "job-b", Cluster: "beta", User: "bob", Subject: "user:bob-id", Provider: "managed", Groups: []string{"devs"}, Action: "destroy", State: "failed", Error: "boom", StartedAt: now.Add(-time.Minute)})

	srv.recordAuditEvent(nil, "settings.update", "requiresRestart=[]")

	// JSON export contains jobs + settings events.
	rec := doReq(handler, http.MethodGet, "/api/jobs/export?format=json", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("export json = %d %s", rec.Code, rec.Body.String())
	}
	if disp := rec.Header().Get("Content-Disposition"); !strings.Contains(disp, "attachment") {
		t.Errorf("content-disposition = %q, want attachment", disp)
	}
	var payload struct {
		Count          int               `json:"count"`
		Total          int               `json:"total"`
		Truncated      bool              `json:"truncated"`
		Jobs           []model.JobRecord `json:"jobs"`
		SettingsEvents []auditEvent      `json:"settingsEvents"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Count != 2 || len(payload.Jobs) != 2 {
		t.Errorf("export count = %d jobs=%d, want 2", payload.Count, len(payload.Jobs))
	}
	foundSettingsUpdate := false
	for _, ev := range payload.SettingsEvents {
		if ev.Action == "settings.update" {
			foundSettingsUpdate = true
		}
	}
	if !foundSettingsUpdate {
		t.Errorf("settingsEvents = %+v, want a settings.update event", payload.SettingsEvents)
	}

	// CSV export with a state filter.
	rec = doReq(handler, http.MethodGet, "/api/jobs/export?format=csv&state=failed", "", nil, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("export csv = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "id,cluster,clusterId") || !strings.Contains(body, "job-b") || strings.Contains(body, "job-a") {
		t.Errorf("csv body unexpected:\n%s", body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Errorf("content-type = %q, want text/csv", ct)
	}

	// Invalid format is a 400.
	if rec := doReq(handler, http.MethodGet, "/api/jobs/export?format=yaml", "", nil, root); rec.Code != http.StatusBadRequest {
		t.Errorf("export bad format = %d, want 400", rec.Code)
	}

	// Visibility: alice (operator, no shared group with bob) exports
	// only jobs she ran — none seeded — so count 0, not bob's job.
	if rec := postJSON(t, handler, "/api/groups", `{"name":"ops","roles":["operator"]}`, root); rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handler, "/api/users", `{"username":"alice","password":"correct-horse-1","groups":["ops"]}`, root); rec.Code != http.StatusCreated {
		t.Fatalf("create user = %d %s", rec.Code, rec.Body.String())
	}
	alice := loginCookies(t, handler, `{"username":"alice","password":"correct-horse-1"}`)
	rec = doReq(handler, http.MethodGet, "/api/jobs/export?format=json", "", nil, alice)
	if rec.Code != http.StatusOK {
		t.Fatalf("alice export = %d %s", rec.Code, rec.Body.String())
	}
	var alicePayload struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &alicePayload); err != nil {
		t.Fatal(err)
	}
	if alicePayload.Count != 0 {
		t.Errorf("alice export count = %d, want 0 (visibility-filtered)", alicePayload.Count)
	}
}
