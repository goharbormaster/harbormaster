package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func nodeTestRecord(platform string) model.ClusterRecord {
	return model.ClusterRecord{
		Name:     "demo",
		Platform: platform,
		Status:   model.ClusterStatusReady,
		Nodes: []model.Node{
			{Name: "demo-control-plane-01.k8s.local", IP: "192.168.1.10", Role: model.NodeRoleControlPlane},
			{Name: "demo-worker-01.k8s.local", IP: "192.168.1.11", Role: model.NodeRoleWorker},
			{Name: "demo-worker-03.k8s.local", IP: "192.168.1.13", Role: model.NodeRoleWorker},
		},
		Config: model.ClusterConfig{
			ClusterName:   "demo",
			ClusterDomain: "k8s.local",
			Worker: model.NodePoolConfig{
				Role:     model.NodeRoleWorker,
				Count:    2,
				VMConfig: model.CreateVMArgs{CPU: 2, RAM: 4096, Template: "pool-template", Disks: []model.Disk{{SizeGB: 30}}},
			},
		},
		Kubeconfig: "/tmp/demo.kubeconfig",
	}
}

func TestNextNodeName(t *testing.T) {
	rec := nodeTestRecord("vmware-workstation")
	if got := nextNodeName(rec, model.NodeRoleWorker); got != "demo-worker-02.k8s.local" {
		t.Errorf("next worker = %q, want first free gap -02", got)
	}
	if got := nextNodeName(rec, model.NodeRoleControlPlane); got != "demo-control-plane-02.k8s.local" {
		t.Errorf("next cp = %q", got)
	}
	if got := nextNodeName(rec, model.NodeRoleLB); got != "demo-lb-01.k8s.local" {
		t.Errorf("next lb = %q", got)
	}
}

func TestResolveAddNodeConfigDefaultsAndOverrides(t *testing.T) {
	rec := nodeTestRecord("vmware-workstation")

	cpu, ram, disks, _, template, err := resolveAddNodeConfig(rec, AddNodeRequest{Role: "worker"})
	if err != nil {
		t.Fatal(err)
	}
	if cpu != 2 || ram != 4096 || template != "pool-template" || len(disks) != 1 || disks[0].SizeGB != 30 {
		t.Errorf("pool defaults not applied: cpu=%d ram=%d disks=%v template=%q", cpu, ram, disks, template)
	}

	cpu, ram, disks, _, template, err = resolveAddNodeConfig(rec, AddNodeRequest{
		Role: "worker", CPU: 8, RAM: 8192, Template: "custom",
		Disks: []model.Disk{{SizeGB: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cpu != 8 || ram != 8192 || template != "custom" || len(disks) != 1 || disks[0].SizeGB != 100 {
		t.Errorf("explicit overrides not applied: cpu=%d ram=%d disks=%v template=%q", cpu, ram, disks, template)
	}

	if _, _, _, _, _, err := resolveAddNodeConfig(rec, AddNodeRequest{Role: "worker", RAM: 128}); err == nil {
		t.Error("ram below minimum must be rejected")
	}

	// Explicit empty disks (all fields removed) means no extra disks,
	// unlike omitted disks which fall back to the pool.
	_, _, disks, _, _, err = resolveAddNodeConfig(rec, AddNodeRequest{Role: "worker", Disks: []model.Disk{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(disks) != 0 {
		t.Errorf("explicit empty disks should stay empty, got %v", disks)
	}
}

func nodeRequest(method, path, body string, pathValues map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range pathValues {
		req.SetPathValue(k, v)
	}
	return req
}

func TestHandleAddNodeValidation(t *testing.T) {
	// External clusters reject adds.
	s := newTestServer(newFakeClusterStore(nodeTestRecord("external")))
	rec := httptest.NewRecorder()
	s.HandleAddNode(rec, nodeRequest(http.MethodPost, "/api/clusters/demo/nodes", `{"role":"worker"}`, map[string]string{"id": "demo"}))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "external") {
		t.Errorf("external add = %d %s, want 400 external", rec.Code, rec.Body.String())
	}

	// Bad role rejected.
	s = newTestServer(newFakeClusterStore(nodeTestRecord("vmware-workstation")))
	rec = httptest.NewRecorder()
	s.HandleAddNode(rec, nodeRequest(http.MethodPost, "/api/clusters/demo/nodes", `{"role":"master"}`, map[string]string{"id": "demo"}))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid role") {
		t.Errorf("bad role = %d %s, want 400 invalid role", rec.Code, rec.Body.String())
	}
}

func TestHandleAddNodeAcceptedStartsJob(t *testing.T) {
	s := newTestServer(newFakeClusterStore(nodeTestRecord("vmware-workstation")))
	rec := httptest.NewRecorder()
	s.HandleAddNode(rec, nodeRequest(http.MethodPost, "/api/clusters/demo/nodes", `{"role":"worker"}`, map[string]string{"id": "demo"}))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("valid add = %d %s, want 202", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["node"] != "demo-worker-02.k8s.local" {
		t.Errorf("planned node = %q, want demo-worker-02.k8s.local", body["node"])
	}
	// Job goroutine will fail fast (no plugin binary in test env) — that's
	// fine; the synchronous validation/response contract is what we assert.
}

func TestHandleDeleteNodeValidation(t *testing.T) {
	tests := []struct {
		name     string
		platform string
		node     string
		wantCode int
		wantBody string
	}{
		{"last control plane", "vmware-workstation", "demo-control-plane-01.k8s.local", http.StatusBadRequest, "last control-plane"},
		{"unknown node", "vmware-workstation", "nope", http.StatusNotFound, "not found"},
		{"external cluster", "external", "demo-worker-01.k8s.local", http.StatusBadRequest, "external"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestServer(newFakeClusterStore(nodeTestRecord(tt.platform)))
			rec := httptest.NewRecorder()
			s.HandleDeleteNode(rec, nodeRequest(http.MethodDelete, "/api/clusters/demo/nodes/"+tt.node, "", map[string]string{"id": "demo", "node": tt.node}))
			if rec.Code != tt.wantCode || !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("delete = %d %s, want %d containing %q", rec.Code, rec.Body.String(), tt.wantCode, tt.wantBody)
			}
		})
	}
}

func TestHandleDeleteNodeAccepted(t *testing.T) {
	s := newTestServer(newFakeClusterStore(nodeTestRecord("vmware-workstation")))
	rec := httptest.NewRecorder()
	s.HandleDeleteNode(rec, nodeRequest(http.MethodDelete, "/api/clusters/demo/nodes/demo-worker-01.k8s.local", "", map[string]string{"id": "demo", "node": "demo-worker-01.k8s.local"}))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("valid delete = %d %s, want 202", rec.Code, rec.Body.String())
	}
}

func TestValidateDeleteTargetsBulkLastCP(t *testing.T) {
	rec := nodeTestRecord("vmware-workstation")
	// Deleting the sole CP among others must be rejected as a set.
	if _, _, msg := validateDeleteTargets(rec, []string{"demo-worker-01.k8s.local", "demo-control-plane-01.k8s.local"}); msg == "" {
		t.Error("bulk including last CP must be rejected")
	}
	// Duplicates collapse and empty input is rejected.
	names, status, msg := validateDeleteTargets(rec, []string{"demo-worker-01.k8s.local", "demo-worker-01.k8s.local"})
	if msg != "" || len(names) != 1 {
		t.Errorf("dedupe failed: names=%v status=%d msg=%q", names, status, msg)
	}
	if _, status, _ := validateDeleteTargets(rec, nil); status != http.StatusBadRequest {
		t.Errorf("empty bulk delete status = %d, want 400", status)
	}
}
