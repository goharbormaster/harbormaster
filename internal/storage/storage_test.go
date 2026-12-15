package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestNewTokenStoreJSONSiblingAndLegacyMigration(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	clusterDir := t.TempDir()

	legacy := model.APIToken{
		ID: "legacy-1", Label: "old token", Subject: "local:admin", Provider: "local",
		Username: "admin", Hash: "legacyhash", CreatedAt: time.Now().UTC(),
	}
	legacyBytes, err := json.Marshal(map[string]any{
		"version": 1,
		"tokens":  []model.APIToken{legacy},
	})
	if err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dataDir, "api-tokens.json")
	if err := os.WriteFile(legacyPath, legacyBytes, 0600); err != nil {
		t.Fatal(err)
	}

	clusterDSN := filepath.Join(clusterDir, "clusters.json")
	store, err := NewTokenStore(clusterDSN, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	got, err := store.GetByHash(ctx, "legacyhash")
	if err != nil || got.ID != "legacy-1" {
		t.Fatalf("legacy token not migrated: %+v, %v", got, err)
	}
	if _, err := os.Stat(legacyPath + ".migrated"); err != nil {
		t.Errorf("legacy file should be renamed to .migrated: %v", err)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Errorf("legacy file should be gone after migration, stat err = %v", err)
	}

	// New writes land next to the cluster file, not in dataDir.
	fresh := model.APIToken{ID: "tok-2", Subject: "sub-9", Provider: "oidc", Hash: "hash2", CreatedAt: time.Now().UTC()}
	if err := store.Upsert(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(clusterDir, "api-tokens.json")
	if _, err := os.Stat(tokenPath); err != nil {
		t.Fatalf("token file should sit next to the cluster file: %v", err)
	}

	// Reopening sees both tokens (migration is idempotent, no legacy left).
	reopened, err := NewTokenStore(clusterDSN, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	list, err := reopened.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("reopened list = %v, %v", list, err)
	}
}

func TestNewTokenStoreDefaultUsesDataDirFile(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	store, err := NewTokenStore("", dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	tok := model.APIToken{ID: "tok-1", Subject: "s", Provider: "local", Hash: "h1", CreatedAt: time.Now().UTC()}
	if err := store.Upsert(ctx, tok); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "api-tokens.json"))
	if err != nil {
		t.Fatalf("default token file missing: %v", err)
	}
	// Legacy envelope format is preserved for the default location
	// (compact JSON; whitespace is not part of the format contract).
	if !strings.Contains(string(data), `"version":1`) || !strings.Contains(string(data), `"tok-1"`) {
		t.Errorf("unexpected token file format: %s", data)
	}
}

func TestNewTokenStoreUnsupportedScheme(t *testing.T) {
	if _, err := NewTokenStore("redis://127.0.0.1:6379", ""); err == nil {
		t.Error("unsupported scheme must fail")
	}
}

func TestTokenJSONPathFor(t *testing.T) {
	cases := map[string]string{
		"clusters.json":         "api-tokens.json",
		`/data/clusters.json`:   filepath.Join("/data", "api-tokens.json"),
		`/data/harbormaster.db`: filepath.Join("/data", "api-tokens.json"),
		`sub/dir/my-store.json`: filepath.Join("sub", "dir", "api-tokens.json"),
	}
	for in, want := range cases {
		if got := tokenJSONPathFor(in); got != want {
			t.Errorf("tokenJSONPathFor(%q) = %q, want %q", in, got, want)
		}
	}
}
