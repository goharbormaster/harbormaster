package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func newBlueprintTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := stores.NewJSONBlueprintStore(filepath.Join(t.TempDir(), "blueprints.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataDir: "."}
	cfg.Normalize()
	return &Server{cfg: cfg, defaultConfig: model.DefaultClusterConfig(), blueprints: store}
}

func TestBlueprintCRUD(t *testing.T) {
	s := newBlueprintTestServer(t)

	// Create (plaintext SSH secrets are stripped).
	body := `{"name":"Prod HA","description":"3 CP","platform":"vmware-workstation",
		"cluster":{"clusterName":"prod","provision":{"SSHConfig":{"SSHPassword":"hunter2","SSHKey":"KEY"}}}}`
	req := httptest.NewRequest(http.MethodPost, "/api/blueprints", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.HandleCreateBlueprint(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body: %s", rec.Code, rec.Body.String())
	}
	var created model.ClusterBlueprint
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Name != "Prod HA" {
		t.Fatalf("created = %+v", created)
	}
	if created.Cluster.Provision.SSHConfig.SSHPassword != "" || created.Cluster.Provision.SSHConfig.SSHKey != "" {
		t.Errorf("plaintext SSH secrets must be stripped: %+v", created.Cluster.Provision.SSHConfig)
	}

	// Get.
	req = httptest.NewRequest(http.MethodGet, "/api/blueprints/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleGetBlueprint(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	// Update.
	body = `{"name":"Prod HA v2","cluster":{"clusterName":"prod"}}`
	req = httptest.NewRequest(http.MethodPut, "/api/blueprints/"+created.ID, strings.NewReader(body))
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleUpdateBlueprint(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body: %s", rec.Code, rec.Body.String())
	}
	var updated model.ClusterBlueprint
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Prod HA v2" || updated.ID != created.ID || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("updated = %+v", updated)
	}

	// List.
	req = httptest.NewRequest(http.MethodGet, "/api/blueprints", nil)
	rec = httptest.NewRecorder()
	s.HandleListBlueprints(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Prod HA v2") {
		t.Fatalf("list status = %d, body: %s", rec.Code, rec.Body.String())
	}

	// Delete, then get is 404.
	req = httptest.NewRequest(http.MethodDelete, "/api/blueprints/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleDeleteBlueprint(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/blueprints/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleGetBlueprint(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete status = %d, want 404", rec.Code)
	}
}

func TestBlueprintCreateRequiresName(t *testing.T) {
	s := newBlueprintTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/blueprints", strings.NewReader(`{"cluster":{}}`))
	rec := httptest.NewRecorder()
	s.HandleCreateBlueprint(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestBlueprintHandlersWithoutStore(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/blueprints", nil)
	rec := httptest.NewRecorder()
	s.HandleListBlueprints(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestBlueprintBuiltins(t *testing.T) {
	s := newBlueprintTestServer(t)

	// The list ships the starter blueprints first.
	req := httptest.NewRequest(http.MethodGet, "/api/blueprints", nil)
	rec := httptest.NewRecorder()
	s.HandleListBlueprints(rec, req)
	var list []model.ClusterBlueprint
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 || !list[0].BuiltIn {
		t.Fatalf("builtin blueprints missing from list: %+v", list)
	}

	// Read one by ID.
	req = httptest.NewRequest(http.MethodGet, "/api/blueprints/builtin-ha-production", nil)
	req.SetPathValue("id", "builtin-ha-production")
	rec = httptest.NewRecorder()
	s.HandleGetBlueprint(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get builtin = %d, want 200", rec.Code)
	}

	// Mutations are rejected.
	req = httptest.NewRequest(http.MethodPut, "/api/blueprints/builtin-ha-production", strings.NewReader("{\"name\":\"x\"}"))
	req.SetPathValue("id", "builtin-ha-production")
	rec = httptest.NewRecorder()
	s.HandleUpdateBlueprint(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("update builtin = %d, want 400", rec.Code)
	}
	req = httptest.NewRequest(http.MethodDelete, "/api/blueprints/builtin-ha-production", nil)
	req.SetPathValue("id", "builtin-ha-production")
	rec = httptest.NewRecorder()
	s.HandleDeleteBlueprint(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete builtin = %d, want 400", rec.Code)
	}
}
