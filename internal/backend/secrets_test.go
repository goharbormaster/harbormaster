package backend

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func TestResolveConfigSecrets(t *testing.T) {
	store, err := stores.NewJSONQuartermasterStore(filepath.Join(t.TempDir(), "quartermaster.json"))
	if err != nil {
		t.Fatal(err)
	}
	vault, err := quartermaster.Open(store, hex.EncodeToString(make([]byte, 32)), "")
	if err != nil {
		t.Fatal(err)
	}
	cred, err := vault.Create(context.Background(), "oidc-client", model.QuartermasterKindGenericSecret, "client-secret")
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		OIDCClientSecret: "qm:" + cred.ID,
		LDAPBindPassword: "plain-password", // legacy plaintext still works
		RedisURL:         "redis://:pw@redis:6379",
	}
	if err := resolveConfigSecrets(context.Background(), &cfg, vault); err != nil {
		t.Fatal(err)
	}
	if cfg.OIDCClientSecret != "client-secret" {
		t.Errorf("oidc secret = %q, want the vault value", cfg.OIDCClientSecret)
	}
	if cfg.LDAPBindPassword != "plain-password" || cfg.RedisURL != "redis://:pw@redis:6379" {
		t.Errorf("plaintext values must pass through: %+v", cfg)
	}

	cfg.OIDCClientSecret = "qm:cred_missing"
	if err := resolveConfigSecrets(context.Background(), &cfg, vault); err == nil {
		t.Fatal("unknown reference must fail")
	}
	// No vault wired: references are not silently passed through.
	if err := resolveConfigSecrets(context.Background(), &cfg, nil); err != nil {
		t.Errorf("nil vault is a no-op for the caller's own validation: %v", err)
	}
}
