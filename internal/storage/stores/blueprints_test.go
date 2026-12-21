package stores

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestJSONBlueprintStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blueprints.json")
	s, err := NewJSONBlueprintStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	bp := model.ClusterBlueprint{
		ID:        "bp1",
		Name:      "Prod HA",
		Platform:  "vmware-workstation",
		Cluster:   model.ClusterConfig{ClusterName: "prod"},
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}
	if err := s.Upsert(ctx, bp); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetByID(ctx, "bp1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Prod HA" || got.Cluster.ClusterName != "prod" || got.Platform != "vmware-workstation" {
		t.Fatalf("round trip = %+v", got)
	}

	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, %v; want 1", len(list), err)
	}

	// A new store instance reads the persisted file.
	s2, err := NewJSONBlueprintStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.GetByID(ctx, "bp1"); err != nil {
		t.Fatalf("reloaded store missing blueprint: %v", err)
	}

	if err := s2.Delete(ctx, "bp1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.GetByID(ctx, "bp1"); !errors.Is(err, ErrBlueprintNotFound) {
		t.Fatalf("after delete err = %v, want ErrBlueprintNotFound", err)
	}
}
