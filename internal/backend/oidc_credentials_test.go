package backend

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goharbormaster/harbormaster/internal/auth"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func TestVaultCredentialBackend(t *testing.T) {
	dir := t.TempDir()
	store, err := stores.NewJSONQuartermasterStore(filepath.Join(dir, "quartermaster.json"))
	if err != nil {
		t.Fatal(err)
	}
	vault, err := quartermaster.Open(store, hex.EncodeToString(make([]byte, 32)), "")
	if err != nil {
		t.Fatal(err)
	}

	// A legacy JSON file is imported once and renamed.
	legacy := []auth.OIDCCredential{{
		Subject: "local:admin", Issuer: "https://idp.example.com", ClientID: "cid",
		RefreshToken: "rt-legacy", ExpiresAt: time.Now(),
	}}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "credentials"), 0o700); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dir, "credentials", "oidc.json")
	if err := os.WriteFile(legacyPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	b := &vaultCredentialBackend{vault: vault, dataDir: dir}
	got, err := b.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RefreshToken != "rt-legacy" {
		t.Fatalf("loaded = %+v", got)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatal("legacy file must be renamed after migration")
	}

	// Save/load round-trip through system records.
	updated := got[0]
	updated.AccessToken = "at-new"
	if err := b.Save(context.Background(), []auth.OIDCCredential{updated}); err != nil {
		t.Fatal(err)
	}
	got, err = b.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].AccessToken != "at-new" {
		t.Fatalf("reloaded = %+v", got)
	}
}
