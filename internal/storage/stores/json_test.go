package stores

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestJSONClusterStoreCRUDAndNotFound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "clusters.json")
	store, err := NewJSONClusterStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := store.Get(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get missing: want ErrNotFound, got %v", err)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 0 {
		t.Errorf("List empty = %v, %v", list, err)
	}

	rec := model.ClusterRecord{Name: "demo", Status: model.ClusterStatusReady}
	if err := store.Upsert(ctx, rec); err != nil {
		t.Fatal(err)
	}
	// Upsert assigns an ID when the record has none.
	list, err = store.List(ctx)
	if err != nil || len(list) != 1 || list[0].ID == "" {
		t.Fatalf("List after upsert = %+v, %v; want 1 record with ID", list, err)
	}
	id := list[0].ID
	got, err := store.Get(ctx, id)
	if err != nil || got.Name != "demo" || got.ID != id {
		t.Errorf("Get by ID after upsert = %+v, %v", got, err)
	}
	// Get is by ID now — a name is not an ID.
	if _, err := store.Get(ctx, "demo"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get by name: want ErrNotFound, got %v", err)
	}
	byName, err := store.GetByName(ctx, "demo")
	if err != nil || len(byName) != 1 || byName[0].ID != id {
		t.Errorf("GetByName(demo) = %+v, %v", byName, err)
	}

	// Duplicate names coexist under distinct IDs.
	dup := model.ClusterRecord{Name: "demo", Status: model.ClusterStatusRegistered}
	if err := store.Upsert(ctx, dup); err != nil {
		t.Fatal(err)
	}
	list, _ = store.List(ctx)
	if len(list) != 2 {
		t.Fatalf("List after duplicate-name upsert = %d records, want 2", len(list))
	}
	ids := map[string]bool{}
	for _, r := range list {
		if r.ID == "" || ids[r.ID] {
			t.Errorf("duplicate/empty ID in list: %+v", r)
		}
		ids[r.ID] = true
	}
	byName, _ = store.GetByName(ctx, "demo")
	if len(byName) != 2 {
		t.Errorf("GetByName(demo) after dup = %d matches, want 2", len(byName))
	}

	// Durability: a fresh store over the same file sees both records.
	reopened, err := NewJSONClusterStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reList, err := reopened.List(ctx)
	if err != nil || len(reList) != 2 {
		t.Errorf("reopened List = %d records, %v; want 2", len(reList), err)
	}
	if _, err := reopened.Get(ctx, id); err != nil {
		t.Errorf("record not persisted to disk: %v", err)
	}

	if err := store.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after delete: want ErrNotFound, got %v", err)
	}
	byName, _ = store.GetByName(ctx, "demo")
	if len(byName) != 1 {
		t.Errorf("GetByName(demo) after delete = %d matches, want 1 (the other survives)", len(byName))
	}
	// Deleting a missing cluster is a no-op, not an error.
	if err := store.Delete(ctx, id); err != nil {
		t.Errorf("second delete should be nil, got %v", err)
	}
}

// Legacy files are name-keyed with no ID in the payload; loading must
// assign IDs, re-key by ID, and persist the migrated layout.
func TestJSONClusterStoreMigratesNameKeyedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clusters.json")
	legacy := `{"demo": {"name": "demo", "status": "ready", "createdAt": "2026-01-01T00:00:00Z", "config": {"clusterName": "demo"}, "pluginConn": {}}}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store, err := NewJSONClusterStore(path)
	if err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("List after legacy load = %+v, %v", list, err)
	}
	if list[0].ID == "" {
		t.Fatal("legacy record was not assigned an ID on load")
	}
	if _, err := store.Get(ctx, list[0].ID); err != nil {
		t.Errorf("Get by migrated ID: %v", err)
	}
	// Migration is persisted: the file is re-keyed by ID now.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"id":"`+list[0].ID+`"`) {
		t.Errorf("migrated file does not carry the assigned ID:\n%s", raw)
	}
	if strings.Contains(string(raw), `"demo":{`) {
		t.Errorf("migrated file still name-keyed:\n%s", raw)
	}
}

func TestJSONClusterStoreCancelledContext(t *testing.T) {
	store, err := NewJSONClusterStore(filepath.Join(t.TempDir(), "c.json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := store.List(ctx); err == nil {
		t.Error("List with cancelled ctx must fail")
	}
	if _, err := store.Get(ctx, "x"); err == nil {
		t.Error("Get with cancelled ctx must fail")
	}
	if err := store.Upsert(ctx, model.ClusterRecord{Name: "x"}); err == nil {
		t.Error("Upsert with cancelled ctx must fail")
	}
}
