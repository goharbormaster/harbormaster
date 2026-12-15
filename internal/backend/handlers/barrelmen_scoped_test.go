package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/api"
	"github.com/goharbormaster/harbormaster/internal/barrelmen"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

// fakeDomainStore is an in-memory storage.DomainStore for tests.
type fakeDomainStore struct {
	mu      sync.Mutex
	records map[string]model.Domain
}

func newFakeDomainStore() *fakeDomainStore {
	return &fakeDomainStore{records: map[string]model.Domain{}}
}

func (s *fakeDomainStore) List(_ context.Context) ([]model.Domain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Domain, 0, len(s.records))
	for _, d := range s.records {
		out = append(out, d)
	}
	return out, nil
}

func (s *fakeDomainStore) GetByName(_ context.Context, name string) (model.Domain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.records[strings.ToLower(name)]
	if !ok {
		return model.Domain{}, fmt.Errorf("%w: %q", storage.ErrDomainNotFound, name)
	}
	return d, nil
}

func (s *fakeDomainStore) Upsert(_ context.Context, d model.Domain) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[strings.ToLower(d.Name)] = d
	return nil
}

func (s *fakeDomainStore) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.records, strings.ToLower(name))
	return nil
}

func (s *fakeDomainStore) Close() error { return nil }

func scopedServer(rec model.ClusterRecord) (*Server, *fakeDomainStore) {
	s := newTestServer(newFakeClusterStore(rec))
	s.domains = newFakeDomainStore()
	s.barrelmen = barrelmen.NewManager(s.cfg.BarrelmenDir, s.cfg.DataDir)
	return s, s.domains.(*fakeDomainStore)
}

func TestClusterBarrelmenScopeRoundTrip(t *testing.T) {
	rec := model.ClusterRecord{
		Name: "edge-1", Domain: "prod",
		Config: model.ClusterConfig{Barrelmen: model.BarrelmanScopeConfig{
			Enabled: true,
			Configs: map[string]map[string]string{"telegram": {"botToken": "stored-token", "chatId": "-1"}},
			Rules:   []model.BarrelmanRule{{Name: "fails", Events: []string{"job.failed"}, Targets: []string{"telegram"}}},
		}},
	}
	s, _ := scopedServer(rec)
	stored := s.store.(*fakeClusterStore)
	var id string
	for k := range stored.records {
		id = k
	}

	// GET returns the scope config with secrets redacted.
	req := httptest.NewRequest(http.MethodGet, "/api/clusters/"+id+"/barrelmen", nil)
	req.SetPathValue("id", id)
	rr := httptest.NewRecorder()
	s.HandleGetClusterBarrelmen(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET cluster barrelmen = %d: %s", rr.Code, rr.Body)
	}
	var got struct {
		Scope     string                       `json:"scope"`
		Enabled   bool                         `json:"enabled"`
		Configs   map[string]map[string]string `json:"configs"`
		Rules     []model.BarrelmanRule        `json:"rules"`
		Inherited map[string]map[string]string `json:"inherited"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Scope != "cluster" || !got.Enabled || got.Configs["telegram"]["botToken"] != barrelmen.RedactedBarrelmanSecret {
		t.Fatalf("GET shape = %+v", got)
	}

	// PUT with the sentinel keeps the stored secret; invalid
	// templates are rejected.
	body := `{"enabled":true,"configs":{"telegram":{"botToken":"********","chatId":"-42"}},"rules":[{"name":"fails","events":["job.failed"],"targets":["telegram"]}]}`
	req = httptest.NewRequest(http.MethodPut, "/api/clusters/"+id+"/barrelmen", strings.NewReader(body))
	req.SetPathValue("id", id)
	rr = httptest.NewRecorder()
	s.HandlePutClusterBarrelmen(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT cluster barrelmen = %d: %s", rr.Code, rr.Body)
	}
	saved := stored.records[id].Config.Barrelmen
	if saved.Configs["telegram"]["botToken"] != "stored-token" || saved.Configs["telegram"]["chatId"] != "-42" {
		t.Fatalf("saved config = %v, want secret preserved + chat updated", saved.Configs["telegram"])
	}
	if live := s.barrelmen.ClusterScopeConfig(id); !live.Enabled || live.Configs["telegram"]["chatId"] != "-42" {
		t.Fatalf("live manager scope = %+v", live)
	}

	req = httptest.NewRequest(http.MethodPut, "/api/clusters/"+id+"/barrelmen", strings.NewReader(`{"enabled":true,"configs":{"log":{"template":"{{ .Title "}}}`))
	req.SetPathValue("id", id)
	rr = httptest.NewRecorder()
	s.HandlePutClusterBarrelmen(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid template PUT = %d, want 400", rr.Code)
	}
}

func TestListBarrelmenAnnotatesConfiguredScopes(t *testing.T) {
	rec := model.ClusterRecord{
		Name: "edge-1", Domain: "prod",
		Config: model.ClusterConfig{Barrelmen: model.BarrelmanScopeConfig{
			Enabled: true,
			Configs: map[string]map[string]string{"log": {"path": "cluster.log"}},
		}},
	}
	s, domains := scopedServer(rec)
	domains.records["prod"] = model.Domain{Name: "prod", Barrelmen: model.BarrelmanScopeConfig{
		Enabled: true,
		Configs: map[string]map[string]string{"log": {"path": "domain.log"}},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/barrelmen", nil)
	rr := httptest.NewRecorder()
	s.HandleListBarrelmen(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET barrelmen = %d: %s", rr.Code, rr.Body)
	}
	var list []api.BarrelmanInfo
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var log *api.BarrelmanInfo
	for i := range list {
		if list[i].Name == "log" {
			log = &list[i]
		}
	}
	if log == nil {
		t.Fatal("built-in log barrelman missing from list")
	}
	want := map[string]bool{"cluster:edge-1": true, "domain:prod": true}
	for _, scope := range log.ConfiguredScopes {
		delete(want, scope)
	}
	if len(want) > 0 {
		t.Fatalf("configuredScopes = %v, missing %v", log.ConfiguredScopes, want)
	}
}

func TestDomainBarrelmenScopeCreatesManagedRecord(t *testing.T) {
	rec := model.ClusterRecord{Name: "edge-1", Domain: "prod"}
	s, domains := scopedServer(rec)

	// GET on an implicit domain: empty scope, not a 404.
	req := httptest.NewRequest(http.MethodGet, "/api/domains/prod/barrelmen", nil)
	req.SetPathValue("domain", "prod")
	rr := httptest.NewRecorder()
	s.HandleGetDomainBarrelmen(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET domain barrelmen = %d: %s", rr.Code, rr.Body)
	}

	body := `{"enabled":true,"configs":{"webhook":{"url":"https://example.invalid/hook","secret":"s3cr3t"}},"rules":[{"name":"all","targets":["webhook"]}]}`
	req = httptest.NewRequest(http.MethodPut, "/api/domains/prod/barrelmen", strings.NewReader(body))
	req.SetPathValue("domain", "prod")
	rr = httptest.NewRecorder()
	s.HandlePutDomainBarrelmen(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT domain barrelmen = %d: %s", rr.Code, rr.Body)
	}
	dom, ok := domains.records["prod"]
	if !ok {
		t.Fatal("PUT should create a managed domain record for the implicit domain")
	}
	if dom.Barrelmen.Configs["webhook"]["secret"] != "s3cr3t" {
		t.Fatalf("domain barrelmen secret not stored: %v", dom.Barrelmen.Configs)
	}
	if live := s.barrelmen.DomainScopeConfig("PROD"); !live.Enabled {
		t.Fatalf("live domain scope not enabled: %+v", live)
	}
	// The response must not leak the stored secret value.
	if strings.Contains(rr.Body.String(), "s3cr3t") {
		t.Fatalf("PUT response leaked secret: %s", rr.Body)
	}
}
