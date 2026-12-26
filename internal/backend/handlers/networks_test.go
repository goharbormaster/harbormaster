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

func newNetworkTestServer(t *testing.T) (*Server, *fakeClusterStore) {
	t.Helper()
	pools, err := stores.NewJSONNetworkPoolStore(filepath.Join(t.TempDir(), "networks.json"))
	if err != nil {
		t.Fatal(err)
	}
	clusters := newFakeClusterStore()
	cfg := config.Config{DataDir: "."}
	cfg.Normalize()
	return &Server{
		cfg:           cfg,
		store:         clusters,
		defaultConfig: model.DefaultClusterConfig(),
		networkPools:  pools,
	}, clusters
}

func TestNetworkPoolCRUD(t *testing.T) {
	s, clusters := newNetworkTestServer(t)

	// Create.
	body := `{"name":"prod","domain":"prod.example.com","cidr":"10.0.0.0/24","gateway":"10.0.0.1","vlan":120}`
	req := httptest.NewRequest(http.MethodPost, "/api/networks", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.HandleCreateNetworkPool(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created model.NetworkPool
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.CIDR != "10.0.0.0/24" || created.VLAN != 120 {
		t.Fatalf("created = %+v", created)
	}

	// Usage with one cluster VIP inside the pool.
	clusters.records["c1"] = model.ClusterRecord{
		ID: "c1", Name: "prod-1",
		Config: model.ClusterConfig{Provision: model.ClusterProvisionConfig{ControlVIP: "10.0.0.50"}},
	}
	req = httptest.NewRequest(http.MethodGet, "/api/networks/"+created.ID+"/usage", nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleGetNetworkPoolUsage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage = %d: %s", rec.Code, rec.Body.String())
	}
	var usage model.PoolUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &usage); err != nil {
		t.Fatal(err)
	}
	// /24 minus network, broadcast and the gateway = 253 allocatable.
	if usage.Capacity != 253 || usage.Used != 1 || usage.Free != 252 {
		t.Fatalf("usage = %+v", usage)
	}

	// Overlapping pool in the same scope -> 409.
	req = httptest.NewRequest(http.MethodPost, "/api/networks",
		strings.NewReader(`{"name":"dup","domain":"prod.example.com","cidr":"10.0.0.128/25"}`))
	rec = httptest.NewRecorder()
	s.HandleCreateNetworkPool(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("overlap = %d, want 409: %s", rec.Code, rec.Body.String())
	}

	// Invalid CIDR -> 400.
	req = httptest.NewRequest(http.MethodPost, "/api/networks", strings.NewReader(`{"name":"bad","cidr":"10.0.0.0/33"}`))
	rec = httptest.NewRecorder()
	s.HandleCreateNetworkPool(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid = %d, want 400", rec.Code)
	}

	// In use -> delete refused with 409.
	req = httptest.NewRequest(http.MethodDelete, "/api/networks/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleDeleteNetworkPool(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("in-use delete = %d, want 409", rec.Code)
	}

	// Free the address, then delete.
	rec1 := clusters.records["c1"]
	rec1.Config.Provision.ControlVIP = ""
	clusters.records["c1"] = rec1
	req = httptest.NewRequest(http.MethodDelete, "/api/networks/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleDeleteNetworkPool(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/networks/"+created.ID, nil)
	req.SetPathValue("id", created.ID)
	rec = httptest.NewRecorder()
	s.HandleGetNetworkPool(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", rec.Code)
	}
}

func TestNetworkPoolHandlersWithoutStore(t *testing.T) {
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/networks", nil)
	rec := httptest.NewRecorder()
	s.HandleListNetworkPools(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}
