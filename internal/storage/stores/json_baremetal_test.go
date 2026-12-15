package stores

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestJSONBareMetalHostStoreCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "baremetal-hosts.json")
	ctx := context.Background()

	s, err := NewJSONBareMetalHostStore(path)
	if err != nil {
		t.Fatalf("NewJSONBareMetalHostStore: %v", err)
	}
	if hosts, err := s.List(ctx); err != nil || len(hosts) != 0 {
		t.Fatalf("List on empty store = %v, %v; want empty", hosts, err)
	}

	now := time.Now()
	host := model.BareMetalHost{
		ID:        "host-1",
		Hostname:  "bm-worker-01.k8s.local",
		Address:   "192.168.37.161",
		State:     model.BareMetalStateFree,
		Labels:    map[string]string{"pool": "worker"},
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.Upsert(ctx, host); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	got, err := s.GetByID(ctx, "host-1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Hostname != host.Hostname || got.Labels["pool"] != "worker" {
		t.Fatalf("GetByID = %+v, want %+v", got, host)
	}
	if _, err := s.GetByID(ctx, "missing"); err == nil {
		t.Fatal("GetByID(missing) succeeded, want error")
	}

	// Mutating the returned clone must not affect the stored record.
	got.Labels["pool"] = "mutated"
	again, _ := s.GetByID(ctx, "host-1")
	if again.Labels["pool"] != "worker" {
		t.Fatalf("stored labels mutated via clone: %v", again.Labels)
	}

	// Persistence: a fresh store over the same file sees the record.
	s2, err := NewJSONBareMetalHostStore(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if hosts, _ := s2.List(ctx); len(hosts) != 1 {
		t.Fatalf("reloaded hosts = %d, want 1", len(hosts))
	}

	if err := s2.Delete(ctx, "host-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s2.Delete(ctx, "host-1"); err == nil {
		t.Fatal("second Delete succeeded, want error")
	}
	if hosts, _ := s2.List(ctx); len(hosts) != 0 {
		t.Fatalf("hosts after delete = %d, want 0", len(hosts))
	}
}
