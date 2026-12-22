package handlers

import (
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
	"github.com/goharbormaster/harbormaster/internal/quartermaster"
	"github.com/goharbormaster/harbormaster/internal/storage/stores"
)

func testServerWithVault(t *testing.T) (*Server, *fakeClusterStore, *quartermaster.Service) {
	t.Helper()
	s, clusters := newDNSTestServer(t)
	store, err := stores.NewJSONQuartermasterStore(filepath.Join(t.TempDir(), "quartermaster.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := quartermaster.Open(store, hex.EncodeToString(make([]byte, 32)), "")
	if err != nil {
		t.Fatal(err)
	}
	s.SetQuartermaster(v)
	return s, clusters, v
}

func TestWebhookSecretCustody(t *testing.T) {
	s, clusters, vault := testServerWithVault(t)
	ctx := t.Context()

	// A fresh webhook secret is stored as a system record; the config
	// keeps only the reference.
	cfg := model.ClusterConfig{WebhookAuth: model.ClusterWebhookConfig{Enabled: true}}
	s.ensureWebhookSecret(ctx, &cfg, "cluster-1")
	if !strings.HasPrefix(cfg.WebhookAuth.Secret, quartermaster.ReferencePrefix) {
		t.Fatalf("secret = %q, want a qm reference", cfg.WebhookAuth.Secret)
	}
	plain, err := vault.ResolveRef(ctx, cfg.WebhookAuth.Secret)
	if err != nil || plain == "" {
		t.Fatalf("resolve = %q, %v", plain, err)
	}

	// The TokenReview lookup resolves the reference before comparing.
	clusters.records["c1"] = model.ClusterRecord{ID: "c1", Name: "one", Config: cfg}
	if rec, ok := s.FindClusterByWebhookSecret(ctx, plain); !ok || rec.ID != "c1" {
		t.Fatalf("find by secret = %+v, %v", rec, ok)
	}
	if _, ok := s.FindClusterByWebhookSecret(ctx, "wrong"); ok {
		t.Fatal("wrong secret must not match")
	}

	// Legacy plaintext values migrate into the vault on first use.
	legacy := model.ClusterConfig{WebhookAuth: model.ClusterWebhookConfig{Enabled: true, Secret: "legacy-plaintext"}}
	s.ensureWebhookSecret(ctx, &legacy, "cluster-2")
	if !strings.HasPrefix(legacy.WebhookAuth.Secret, quartermaster.ReferencePrefix) {
		t.Fatalf("legacy secret = %q, want migrated to a qm reference", legacy.WebhookAuth.Secret)
	}
	if got, _ := vault.ResolveRef(ctx, legacy.WebhookAuth.Secret); got != "legacy-plaintext" {
		t.Fatalf("migrated value = %q", got)
	}

	// Without a vault the plaintext fallback still works.
	s.SetQuartermaster(nil)
	plainCfg := model.ClusterConfig{WebhookAuth: model.ClusterWebhookConfig{Enabled: true}}
	s.ensureWebhookSecret(ctx, &plainCfg, "cluster-3")
	if plainCfg.WebhookAuth.Secret == "" || strings.HasPrefix(plainCfg.WebhookAuth.Secret, quartermaster.ReferencePrefix) {
		t.Fatalf("fallback secret = %q", plainCfg.WebhookAuth.Secret)
	}
}
