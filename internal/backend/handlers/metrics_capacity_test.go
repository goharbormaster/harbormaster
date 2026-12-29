package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestLiveClusterCapacityCachesProbe(t *testing.T) {
	s := &Server{}
	calls := 0
	s.capacityProbe = func(context.Context, model.ClusterRecord) (int, int, int) {
		calls++
		return 16, 15900, 4
	}
	rec := model.ClusterRecord{ID: "c1", Kubeconfig: "c1.yaml"}

	cpu, mem, gpu := s.liveClusterCapacity(context.Background(), rec)
	if cpu != 16 || mem != 15900 || gpu != 4 {
		t.Fatalf("capacity = %d/%d/%d, want 16/15900/4", cpu, mem, gpu)
	}
	// The second call is served from the cache.
	_, _, _ = s.liveClusterCapacity(context.Background(), rec)
	if calls != 1 {
		t.Fatalf("probe calls = %d, want 1 (cached)", calls)
	}

	// No kubeconfig: nothing to probe.
	if cpu, mem, gpu := s.liveClusterCapacity(context.Background(), model.ClusterRecord{ID: "c2"}); cpu != 0 || mem != 0 || gpu != 0 {
		t.Fatalf("no-kubeconfig capacity = %d/%d/%d, want 0/0/0", cpu, mem, gpu)
	}

	// A stale cache entry triggers a fresh probe.
	s.capacityMu.Lock()
	s.capacity["c1"] = capacityEntry{cpu: 1, memMB: 1, gpu: 1, probedAt: time.Now().Add(-2 * capacityCacheTTL)}
	s.capacityMu.Unlock()
	if cpu, _, _ := s.liveClusterCapacity(context.Background(), rec); cpu != 16 {
		t.Fatalf("stale cache cpu = %d, want fresh 16", cpu)
	}
	if calls != 2 {
		t.Fatalf("probe calls = %d, want 2", calls)
	}
}

func TestMetricsSnapshotIncludesLiveCapacity(t *testing.T) {
	store := newFakeClusterStore()
	store.records["c1"] = model.ClusterRecord{
		ID:         "c1",
		Name:       "external",
		Kubeconfig: "c1.yaml",
		Status:     model.ClusterStatusReady,
	}
	s := newTestServer(store)
	s.capacityProbe = func(context.Context, model.ClusterRecord) (int, int, int) {
		return 8, 4096, 2
	}

	snap, err := s.collectMetricsSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Clusters) != 1 {
		t.Fatalf("clusters = %d, want 1", len(snap.Clusters))
	}
	got := snap.Clusters[0]
	if got.LiveCPU != 8 || got.LiveMemoryMB != 4096 || got.LiveGPU != 2 {
		t.Fatalf("live capacity = %d/%d/%d, want 8/4096/2", got.LiveCPU, got.LiveMemoryMB, got.LiveGPU)
	}
}

func TestMetricsSnapshotProbesGPUWhenPoolsHaveNone(t *testing.T) {
	store := newFakeClusterStore()
	store.records["c1"] = model.ClusterRecord{
		ID:         "c1",
		Name:       "gpu-wsl",
		Kubeconfig: "c1.yaml",
		Status:     model.ClusterStatusReady,
		Config: model.ClusterConfig{
			ControlPlane: model.NodePoolConfig{Count: 1, VMConfig: model.CreateVMArgs{CPU: 4, RAM: 8192}},
		},
	}
	s := newTestServer(store)
	s.capacityProbe = func(context.Context, model.ClusterRecord) (int, int, int) {
		return 8, 4096, 2
	}

	snap, err := s.collectMetricsSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := snap.Clusters[0]
	// The pool still provides CPU/memory, so only the GPU count is live.
	if got.CPU != 4 || got.MemoryMB != 8192 {
		t.Fatalf("pool capacity = %d/%d, want 4/8192", got.CPU, got.MemoryMB)
	}
	if got.LiveCPU != 0 || got.LiveMemoryMB != 0 {
		t.Fatalf("live cpu/mem = %d/%d, want 0/0 (pool values win)", got.LiveCPU, got.LiveMemoryMB)
	}
	if got.LiveGPU != 2 {
		t.Fatalf("live gpu = %d, want 2", got.LiveGPU)
	}
}
